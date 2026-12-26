package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"

	"golang.org/x/sync/errgroup"
)

var ErrSeriesIdentity = errors.New(
	"series provider identity changed or could not be verified",
)

type TVHit struct {
	TVResult
	TMDBID uint32
}

// SearchTV maps TMDB TV hits into the library's TVDB identity space.
// A TMDB movie ID or an unmapped TV ID is never a library identifier.
func (t *TMDB) SearchTV(
	ctx context.Context,
	q string,
	year uint16,
) ([]TVHit, error) {
	p := url.Values{"query": {q}}
	if year != 0 {
		p.Set("first_air_date_year", fmt.Sprint(year))
	}
	var hits struct {
		Results []struct {
			ID       uint32
			Name     string
			Original string `json:"original_name"`
			Date     string `json:"first_air_date"`
		}
	}
	if err := t.get(
		ctx,
		"/3/search/tv",
		t.withLang(p, t.language),
		&hits,
	); err != nil {
		return nil, err
	}
	out := make([]TVHit, min(10, len(hits.Results)))
	g, c := errgroup.WithContext(ctx)
	g.SetLimit(4)
	for i, r := range hits.Results[:len(out)] {
		g.Go(func() error {
			var ids struct {
				ID   uint32
				TVDB uint32 `json:"tvdb_id"`
			}
			if err := t.get(
				c,
				fmt.Sprintf("/3/tv/%d/external_ids", r.ID),
				nil,
				&ids,
			); err != nil {
				// Keep the read-only hit if its external mapping is unavailable.
				ids.TVDB = 0
				ids.ID = r.ID
			}
			if ids.ID == r.ID && r.ID != 0 && r.Name != "" {
				out[i] = TVHit{
					TMDBID:        r.ID,
					TVDBID:        ids.TVDB,
					Title:         r.Name,
					OriginalTitle: r.Original,
					Year:          extractYear(r.Date),
				}
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	keep := out[:0]
	for _, r := range out {
		if r.TMDBID != 0 {
			keep = append(keep, r)
		}
	}
	return keep, nil
}

func (t *TMDB) TVByTVDB(ctx context.Context, id uint32) (*TVDetails, error) {
	var match struct {
		Shows []struct{ ID uint32 } `json:"tv_results"`
	}
	if err := t.get(
		ctx,
		fmt.Sprintf("/3/find/%d", id),
		url.Values{"external_source": {"tvdb_id"}},
		&match,
	); err != nil {
		return nil, err
	}
	if len(match.Shows) != 1 || match.Shows[0].ID == 0 {
		return nil, ErrSeriesIdentity
	}
	if id == 0 {
		return nil, ErrNotFound
	}
	return t.TVDetailsByID(ctx, match.Shows[0].ID, id, nil)
}

func (t *TMDB) TVDetailsByID(
	ctx context.Context,
	tmdbID, id uint32,
	seasonFilter *uint16,
) (*TVDetails, error) {
	return t.tvDetails(ctx, tmdbID, id, seasonFilter, id != 0)
}

// TVForRegistration accepts only series with no TVDB mapping. A new
// mapping requires a fresh search and approval under the mapped identity.
func (t *TMDB) TVForRegistration(
	ctx context.Context,
	tmdbID uint32,
) (*TVDetails, error) {
	return t.tvDetails(ctx, tmdbID, 0, nil, true)
}

func (t *TMDB) tvDetails(
	ctx context.Context,
	tmdbID, id uint32,
	seasonFilter *uint16,
	full bool,
) (*TVDetails, error) {
	base := fmt.Sprintf("/3/tv/%d", tmdbID)
	var show struct {
		ID           uint32
		Name, Status string
		Original     string `json:"original_name"`
		Date         string `json:"first_air_date"`
		External     struct {
			TVDB json.RawMessage `json:"tvdb_id"`
			IMDB string          `json:"imdb_id"`
		} `json:"external_ids"`
		Seasons []struct {
			Number uint16 `json:"season_number"`
			Count  int    `json:"episode_count"`
			Name   string
		}
	}
	if err := t.get(
		ctx,
		base,
		t.withLang(url.Values{"append_to_response": {"external_ids"}}, t.language),
		&show,
	); err != nil {
		return nil, err
	}
	var externalID uint32
	if len(show.External.TVDB) > 0 &&
		json.Unmarshal(show.External.TVDB, &externalID) != nil {
		return nil, ErrSeriesIdentity
	}
	if tmdbID == 0 || show.ID != tmdbID || show.Name == "" ||
		len(show.Seasons) == 0 ||
		len(show.Seasons) > 64 {
		return nil, ErrSeriesIdentity
	}
	// Missing external_ids may be a partial response. Only explicit null
	// verifies that the provider has no TVDB mapping.
	if full &&
		(externalID != id || (id == 0 && string(show.External.TVDB) != "null")) {
		return nil, ErrSeriesIdentity
	}
	d := &TVDetails{
		TMDBTVID:      tmdbID,
		TVDBID:        externalID,
		Title:         show.Name,
		OriginalTitle: show.Original,
		Year:          extractYear(show.Date),
		IMDbID:        show.External.IMDB,
		FirstAired:    show.Date,
		Status:        "continuing",
		Type:          SeriesStandard,
	}
	if show.Status == "Ended" || show.Status == "Canceled" {
		d.Status = "ended"
	}
	eps := make([][]EpisodeInfo, len(show.Seasons))
	seen := map[uint16]bool{}
	for _, s := range show.Seasons {
		if seen[s.Number] {
			return nil, ErrSeriesIdentity
		}
		seen[s.Number] = true
		d.Seasons = append(
			d.Seasons,
			SeasonInfo{Number: s.Number, Name: s.Name, EpisodeCount: s.Count},
		)
	}
	g, c := errgroup.WithContext(ctx)
	g.SetLimit(4)
	for i, s := range show.Seasons {
		// Summaries need only the show document. Only registration fetches
		// all episode lists after checking the external identity.
		if !full && seasonFilter == nil {
			if s.Count < 0 || s.Count > 65535 {
				return nil, ErrSeriesIdentity
			}
			continue
		}
		if !full && *seasonFilter != s.Number {
			continue
		}
		g.Go(func() error {
			var season struct {
				Number   uint16 `json:"season_number"`
				Episodes []struct {
					Number uint16 `json:"episode_number"`
					Season uint16 `json:"season_number"`
					Name   string
					Date   string `json:"air_date"`
				}
			}
			if err := t.get(
				c,
				fmt.Sprintf("%s/season/%d", base, s.Number),
				t.withLang(url.Values{}, t.language),
				&season,
			); err != nil {
				return err
			}
			if season.Number != s.Number || len(season.Episodes) > 2000 {
				return ErrNotFound
			}
			used := map[uint16]bool{}
			for _, e := range season.Episodes {
				if e.Season != s.Number || used[e.Number] {
					return ErrNotFound
				}
				used[e.Number] = true
				eps[i] = append(
					eps[i],
					EpisodeInfo{
						Number:       e.Number,
						SeasonNumber: s.Number,
						Title:        e.Name,
						AirDate:      ParseISODate(e.Date),
					},
				)
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	for _, rows := range eps {
		d.Episodes = append(d.Episodes, rows...)
	}
	return d, nil
}
