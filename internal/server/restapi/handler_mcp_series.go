package restapi

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/datahearth/streamline/ent"
	"github.com/datahearth/streamline/ent/downloadrecord"
	"github.com/datahearth/streamline/ent/episode"
	"github.com/datahearth/streamline/internal/auth"
	"github.com/datahearth/streamline/internal/download"
	"github.com/datahearth/streamline/internal/indexer"
	"github.com/datahearth/streamline/internal/metadata"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type tvQuery struct {
	Query string `json:"query"`
	Year  uint16 `json:"year,omitempty"`
}
type tvDetail struct {
	ID     uint32  `json:"tmdb_tv_id"`
	Season *uint16 `json:"season,omitempty"`
	Offset uint16  `json:"offset,omitempty"`
}
type tvAdd struct {
	ID      uint32 `json:"tvdb_id,omitempty"`
	TMDB    uint32 `json:"tmdb_tv_id,omitempty"`
	Confirm bool   `json:"confirm"`
}
type tvRelease struct {
	ID      uint32 `json:"series_id"`
	Season  uint16 `json:"season"`
	Episode uint16 `json:"episode,omitempty"`
}
type tvStart struct {
	Choice  string `json:"choice_id"`
	Confirm bool   `json:"confirm"`
}
type tvAdder interface {
	AddManualSeries(context.Context, *metadata.TVDetails) (*ent.TVShow, error)
}
type tvGrabber interface {
	GrabTVLimited(
		context.Context,
		indexer.SearchResult,
		[]uint32,
		int64,
	) (*ent.DownloadRecord, error)
}

type tmdbFinder interface {
	FindTVShowByTMDBTVID(context.Context, uint32) (*ent.TVShow, error)
}

func (s *Server) seriesByIdentity(
	ctx context.Context,
	tvdb, tmdb uint32,
) (*ent.TVShow, error) {
	var result *ent.TVShow
	if tmdb != 0 {
		f, ok := s.store.(tmdbFinder)
		if !ok {
			return nil, errTV
		}
		var err error
		result, err = f.FindTVShowByTMDBTVID(ctx, tmdb)
		if err != nil {
			return nil, err
		}
	}
	if tvdb == 0 {
		return result, nil
	}
	mapped, err := s.store.FindTVShowByTVDBID(ctx, tvdb)
	if err != nil {
		return nil, err
	}
	if result != nil &&
		(result.TvdbID != 0 && result.TvdbID != tvdb || mapped != nil && result.ID != mapped.ID) {
		return nil, errTV
	}
	if mapped != nil && tmdb != 0 && mapped.TmdbTvID != 0 &&
		mapped.TmdbTvID != tmdb {
		return nil, errTV
	}
	if result != nil {
		return result, nil
	}
	return mapped, nil
}

var errTV = errors.New("series operation unavailable or invalid, check the library")

func tvTargets(show *ent.TVShow, in tvRelease, now time.Time) []uint32 {
	if show == nil || in.ID == 0 || show.ID != in.ID {
		return nil
	}
	var ids []uint32
	for _, se := range show.Edges.Seasons {
		if se.Number != in.Season {
			continue
		}
		for _, e := range se.Edges.Episodes {
			if (in.Episode == 0 || e.Number == in.Episode) &&
				e.Status == episode.StatusWanted &&
				!e.AirDate.IsZero() &&
				!e.AirDate.After(now) {
				ids = append(ids, e.ID)
			}
		}
	}
	slices.Sort(ids)
	return ids
}

func (s *Server) registerMCPSeries(server *mcp.Server) {
	var writes sync.Mutex
	provider, _ := s.metadata.(*metadata.TMDB)
	choices := &releaseChoices{entries: make(map[string]releaseChoice)}
	nonDestructive := false
	schema := func(required []string, optional ...string) map[string]any {
		props := map[string]any{}
		for _, key := range append(slices.Clone(required), optional...) {
			minValue, maxValue := 1, 4294967295
			switch key {
			case "confirm":
				props[key] = map[string]any{"type": "boolean"}
				continue
			case "query", "choice_id":
				props[key] = map[string]any{"type": "string"}
				continue
			case "episode":
				maxValue = 65535
			case "season", "offset":
				minValue, maxValue = 0, 65535
			case "year":
				minValue, maxValue = 0, 9999
			}
			props[key] = map[string]any{
				"type":    "integer",
				"minimum": minValue,
				"maximum": maxValue,
			}
		}
		return map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties":           props,
			"required":             required,
		}
	}
	schemas := map[string]any{
		"search_series_titles":   schema([]string{"query"}, "year"),
		"get_series_details":     schema([]string{"tmdb_tv_id"}, "season", "offset"),
		"search_series_releases": schema([]string{"series_id", "season"}, "episode"),
		"add_series_to_library": schema(
			[]string{"confirm"},
			"tvdb_id",
			"tmdb_tv_id",
		),
		"start_series_download": schema([]string{"choice_id", "confirm"}),
	}
	read := func(n, d string) *mcp.Tool {
		return &mcp.Tool{
			Name:        n,
			InputSchema: schemas[n],
			Description: d,
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		}
	}
	mcp.AddTool(
		server,
		read(
			"search_series_titles",
			"Search TV series by title and optional year. Use tmdb_tv_id for details, tvdb_id for registration if present or tmdb_tv_id otherwise and series_id for releases.",
		),
		func(ctx context.Context, _ *mcp.CallToolRequest, in tvQuery) (*mcp.CallToolResult, any, error) {
			q := strings.TrimSpace(in.Query)
			if provider == nil || q == "" || len(q) > 512 || in.Year > 9999 {
				return nil, nil, errTV
			}
			hits, err := provider.SearchTV(ctx, q, in.Year)
			if err != nil {
				return nil, nil, errTV
			}
			rows := []map[string]any{}
			for _, h := range hits {
				row := map[string]any{
					"title":      h.Title,
					"year":       h.Year,
					"tmdb_tv_id": h.TMDBID,
				}
				if h.TVDBID != 0 {
					row["tvdb_id"] = h.TVDBID
				}
				existing, err := s.seriesByIdentity(ctx, h.TVDBID, h.TMDBID)
				if err != nil {
					return nil, nil, errTV
				}
				if existing != nil {
					row["series_id"] = existing.ID
				}
				rows = append(rows, row)
			}
			return mcpMediaResult(map[string]any{"series": rows})
		},
	)
	mcp.AddTool(
		server,
		read(
			"get_series_details",
			"List seasons by tmdb_tv_id. Supply season to list episodes, 40 per page. Increase offset by 40 for the next page.",
		),
		func(ctx context.Context, _ *mcp.CallToolRequest, in tvDetail) (*mcp.CallToolResult, any, error) {
			if provider == nil || in.ID == 0 {
				return nil, nil, errTV
			}
			d, err := provider.TVDetailsByID(ctx, in.ID, 0, in.Season)
			if err != nil {
				return nil, nil, errTV
			}
			rows := []map[string]any{}
			if in.Season == nil {
				for _, se := range d.Seasons {
					count := se.EpisodeCount
					rows = append(
						rows,
						map[string]any{"season": se.Number, "count": count},
					)
				}
			} else {
				for _, ep := range d.Episodes {
					if ep.SeasonNumber != *in.Season {
						continue
					}
					item := map[string]any{
						"season":  ep.SeasonNumber,
						"episode": ep.Number,
					}
					if ep.Title != "" {
						item["title"] = ep.Title
					}
					rows = append(rows, item)
				}
			}
			start := min(int(in.Offset), len(rows))
			return mcpMediaResult(
				map[string]any{"entries": rows[start:min(start+40, len(rows))]},
			)
		},
	)
	mcp.AddTool(
		server,
		&mcp.Tool{
			Name:        "add_series_to_library",
			InputSchema: schemas["add_series_to_library"],
			Annotations: &mcp.ToolAnnotations{DestructiveHint: &nonDestructive},
			Description: "Register a TV series after explicit approval using exactly one ID from search: tvdb_id when present, otherwise tmdb_tv_id. New series are unmonitored. No download.",
		},
		func(ctx context.Context, _ *mcp.CallToolRequest, in tvAdd) (*mcp.CallToolResult, any, error) {
			if (in.ID == 0) == (in.TMDB == 0) || !in.Confirm {
				return nil, nil, errTV
			}
			if provider == nil {
				return nil, nil, errTV
			}
			if !writes.TryLock() {
				return nil, nil, errors.New("another series change is in progress")
			}
			ctx, cancel := context.WithTimeout(ctx, 14*time.Second)
			defer cancel()
			defer writes.Unlock()
			show, err := s.seriesByIdentity(ctx, in.ID, in.TMDB)
			if err != nil {
				return nil, nil, errTV
			}
			if show == nil {
				svc, ok := s.tvshows.(tvAdder)
				if !ok {
					return nil, nil, errTV
				}
				var d *metadata.TVDetails
				if in.TMDB != 0 {
					d, err = provider.TVForRegistration(ctx, in.TMDB)
				} else {
					d, err = provider.TVByTVDB(ctx, in.ID)
				}
				if err != nil || d.TVDBID != in.ID || len(d.Episodes) == 0 {
					return nil, nil, errTV
				}
				other, err := s.seriesByIdentity(ctx, d.TVDBID, d.TMDBTVID)
				if err != nil || other != nil {
					return nil, nil, errTV
				}
				show, err = svc.AddManualSeries(ctx, d)
				if err != nil || show == nil {
					return nil, nil, errTV
				}
			}
			out := map[string]any{
				"series_id": show.ID,
				"title":     show.Title,
				"year":      show.Year,
				"monitored": show.Monitored,
			}
			if in.TMDB != 0 {
				out["tmdb_tv_id"] = show.TmdbTvID
			} else {
				out["tvdb_id"] = show.TvdbID
			}
			return mcpMediaResult(out)
		},
	)
	mcp.AddTool(
		server,
		read(
			"search_series_releases",
			"Find releases for a library series_id and season. Specify a positive episode for one episode or omit it for a season pack. Ask the user to select one release.",
		),
		func(ctx context.Context, _ *mcp.CallToolRequest, in tvRelease) (*mcp.CallToolResult, any, error) {
			if in.ID == 0 {
				return nil, nil, errTV
			}
			show, err := s.tvshows.Get(ctx, in.ID)
			if err != nil {
				return nil, nil, errTV
			}
			ids := tvTargets(show, in, time.Now())
			if len(ids) == 0 {
				return nil, nil, errTV
			}
			var results []SearchResult
			if in.Episode > 0 {
				if len(ids) != 1 {
					return nil, nil, errTV
				}
				r, e := s.BrowseEpisodeReleases(
					ctx,
					BrowseEpisodeReleasesRequestObject{Id: in.ID, EpisodeId: ids[0]},
				)
				rows, ok := r.(BrowseEpisodeReleases200JSONResponse)
				if e != nil || !ok {
					return nil, nil, errTV
				}
				results = rows.Items
			} else {
				r, e := s.BrowseSeasonReleases(
					ctx,
					BrowseSeasonReleasesRequestObject{Id: in.ID, Number: in.Season},
				)
				rows, ok := r.(BrowseSeasonReleases200JSONResponse)
				if e != nil || !ok {
					return nil, nil, errTV
				}
				results = rows.Items
			}
			options := []mcpReleaseOption{}
			for _, r := range results {
				if !validMCPRelease(r) {
					continue
				}
				key, ok := choices.offer(
					releaseChoice{
						userID:   auth.ClaimsFromContext(ctx).UserID,
						release:  r,
						tv:       in,
						episodes: ids,
						tmdbTV:   show.TmdbTvID,
						tvdb:     show.TvdbID,
					},
					time.Now(),
				)
				if !ok {
					if len(options) == 0 {
						return nil, nil, errors.New("too many pending selections")
					}
					break
				}
				options = append(
					options,
					mcpReleaseOption{
						ID:         key,
						Title:      r.Title,
						Size:       r.Size,
						Seeders:    r.Seeders,
						Resolution: r.Resolution,
					},
				)
				if len(options) == 15 {
					break
				}
			}
			return mcpMediaResult(
				map[string]any{
					"series_title": show.Title,
					"series_id":    show.ID,
					"releases":     options,
				},
			)
		},
	)
	mcp.AddTool(
		server,
		&mcp.Tool{
			Name:        "start_series_download",
			InputSchema: schemas["start_series_download"],
			Annotations: &mcp.ToolAnnotations{DestructiveHint: &nonDestructive},
			Description: "Start the exact TV release selected from search_series_releases. Require explicit approval and confirm=true.",
		},
		func(ctx context.Context, _ *mcp.CallToolRequest, in tvStart) (*mcp.CallToolResult, any, error) {
			if !in.Confirm {
				return nil, nil, errTV
			}
			grab, ok := s.downloads.(tvGrabber)
			if !ok {
				return nil, nil, errTV
			}
			if !writes.TryLock() {
				return nil, nil, errors.New("another series change is in progress")
			}
			defer writes.Unlock()
			c, ok := choices.consume(
				in.Choice,
				auth.ClaimsFromContext(ctx).UserID,
				time.Now(),
			)
			if !ok || c.tv.ID == 0 || len(c.episodes) == 0 ||
				!validMCPRelease(c.release) {
				return nil, nil, errTV
			}
			show, err := s.tvshows.Get(ctx, c.tv.ID)
			if err != nil || show == nil || show.TmdbTvID != c.tmdbTV ||
				show.TvdbID != c.tvdb ||
				!slices.Equal(c.episodes, tvTargets(show, c.tv, time.Now())) {
				return nil, nil, errTV
			}
			release, err := toIndexerResult(&c.release)
			if err != nil {
				return nil, nil, errTV
			}
			// The record is filed under one episode whatever the release covers;
			// the queue, the history and a stalled replacement read its scope.
			scope := downloadrecord.ScopeSeason
			if c.tv.Episode > 0 {
				scope = downloadrecord.ScopeEpisode
			}
			rec, err := grab.GrabTVLimited(
				download.Scoped(ctx, scope),
				release,
				c.episodes,
				maxMCPRelease,
			)
			if errors.Is(err, download.ErrPayloadSize) {
				return nil, nil, errors.New("cannot verify payload within 10 GB")
			}
			if errors.Is(err, download.ErrAlreadyDownloading) ||
				errors.Is(err, download.ErrTorrentAlreadyExists) {
				return nil, nil, errors.New("already in queue")
			}
			if err != nil || rec == nil {
				return nil, nil, errors.New(
					"dispatch unconfirmed, check the queue before any further action",
				)
			}
			s.markGrabbedEpisodes(ctx, c.episodes)
			return mcpMediaResult(
				map[string]any{
					"series_id":     show.ID,
					"season":        c.tv.Season,
					"episode":       c.tv.Episode,
					"download_id":   rec.ID,
					"dispatched_at": time.Now().UTC(),
				},
			)
		},
	)
}

// markGrabbedEpisodes moves the episodes a TV grab was made for to
// "downloading": GrabTVLimited leaves that to its caller, and an episode left
// on "wanted" is offered for a second grab and passed over by every later
// transition of the download. The client holds the torrent by now, so the marks
// are written whether or not ctx has ended, as the record was.
func (s *Server) markGrabbedEpisodes(ctx context.Context, ids []uint32) {
	mark, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	for _, id := range ids {
		if _, err := s.store.MarkEpisodeDownloading(mark, id); err != nil {
			slog.WarnContext(ctx, "grab series over mcp: mark downloading failed",
				"episode.id", id, "error", err)
		}
	}
}
