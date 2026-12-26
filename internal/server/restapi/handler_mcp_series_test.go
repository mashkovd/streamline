package restapi

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/datahearth/streamline/ent"
	"github.com/datahearth/streamline/ent/downloadrecord"
	"github.com/datahearth/streamline/ent/episode"
	"github.com/datahearth/streamline/internal/download"
	"github.com/datahearth/streamline/internal/indexer"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/stretchr/testify/mock"
)

// scopeGrabber keeps what the context of a TV grab says about it.
type scopeGrabber struct {
	download.Downloader
	scope     downloadrecord.Scope
	ids       []uint32
	automatic bool
	err       error
}

func (g *scopeGrabber) GrabTVLimited(
	ctx context.Context,
	_ indexer.SearchResult,
	ids []uint32,
	_ int64,
) (*ent.DownloadRecord, error) {
	g.scope = download.ScopeOf(ctx)
	g.ids = ids
	g.automatic = download.IsAutomatic(ctx)
	if g.err != nil {
		return nil, g.err
	}
	return &ent.DownloadRecord{ID: 3}, nil
}

var _ = Describe("Series MCP", Label("unit", "media-mcp"), func() {
	It("refuses missing confirmation without dispatch", func(ctx SpecContext) {
		session := connectMediaMCP(ctx, New(Deps{}))
		for name, args := range map[string]map[string]any{
			"add_series_to_library": {"tvdb_id": 12, "confirm": false},
			"start_series_download": {"choice_id": "x", "confirm": false},
		} {
			res, e := session.CallTool(
				ctx,
				&mcp.CallToolParams{Name: name, Arguments: args},
			)
			Expect(e).NotTo(HaveOccurred())
			Expect(res.IsError).To(BeTrue())
		}
	})
	// chooseRelease searches a show whose season 1 has two wanted episodes, for
	// one of them or the season when episodeNumber is 0, and returns the choice
	// a download starts from.
	chooseRelease := func(
		ctx SpecContext, episodeNumber int, grabber *scopeGrabber,
	) (*apiKeyApp, *mcp.ClientSession, map[string]any) {
		GinkgoHelper()
		app := newAPIKeyApp()
		show := &ent.TVShow{ID: 12, Title: "Example", TmdbTvID: 77}
		season := &ent.Season{Number: 1}
		show.Edges.Seasons = []*ent.Season{season}
		for i := range 2 {
			season.Edges.Episodes = append(season.Edges.Episodes, &ent.Episode{
				ID: uint32(i + 1), Number: uint16(i + 1),
				Status: episode.StatusWanted, AirDate: time.Now().Add(-time.Hour),
			})
		}
		found := []indexer.SearchResult{
			{
				Title:    "Example S01 1080p",
				Download: "magnet:?xt=urn:btih:abc123",
				Size:     5,
			},
		}
		app.tvshows.EXPECT().Get(mock.Anything, uint32(12)).Return(show, nil)
		// The show has no TVDB id: the search runs on its titles alone.
		args := map[string]any{"series_id": 12, "season": 1}
		if episodeNumber > 0 {
			args["episode"] = episodeNumber
			app.indexers.EXPECT().SearchEpisode(
				mock.Anything, mock.Anything, mock.Anything, uint32(0), "",
				uint16(1), uint16(episodeNumber), mock.Anything,
			).Return(found, 0, nil).Once()
		} else {
			app.indexers.EXPECT().SearchSeason(
				mock.Anything, mock.Anything, mock.Anything, uint32(0), "", uint16(1),
			).
				Return(found, nil).Once()
			app.store.EXPECT().SeasonEpisodeCounts(mock.Anything, mock.Anything).
				Return(nil, nil).Maybe()
		}
		app.store.EXPECT().ListReleaseGrabs(
			mock.Anything, uint32(0), uint32(12), mock.Anything, mock.Anything,
		).Return(nil, nil).Once()
		session := connectMediaMCP(ctx, New(Deps{
			TVShows: app.tvshows, Indexers: app.indexers,
			Store: app.store, Downloads: grabber,
		}))
		res, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name: "search_series_releases", Arguments: args,
		})
		Expect(err).NotTo(HaveOccurred())
		raw := res.Content[0].(*mcp.TextContent).Text
		Expect(res.IsError).To(BeFalse(), raw)
		var options struct {
			Releases []mcpReleaseOption `json:"releases"`
		}
		Expect(json.Unmarshal([]byte(raw), &options)).To(Succeed())
		Expect(options.Releases).To(HaveLen(1))
		return app, session, map[string]any{
			"choice_id": options.Releases[0].ID, "confirm": true,
		}
	}

	DescribeTable(
		"files a grab under the scope its release covers and marks its episodes",
		func(ctx SpecContext, episodeNumber int, want downloadrecord.Scope, ids []uint32) {
			grabber := &scopeGrabber{}
			app, session, choice := chooseRelease(ctx, episodeNumber, grabber)
			var marked []uint32
			app.store.EXPECT().MarkEpisodeDownloading(mock.Anything, mock.Anything).
				RunAndReturn(func(_ context.Context, id uint32) (bool, error) {
					marked = append(marked, id)
					// One row that cannot be written leaves the others to mark
					// and the download reported as started.
					return false, errors.New("database is locked")
				})
			res, err := session.CallTool(ctx, &mcp.CallToolParams{
				Name: "start_series_download", Arguments: choice,
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(res.IsError).To(BeFalse(), res.Content[0].(*mcp.TextContent).Text)
			Expect(grabber.scope).To(Equal(want))
			Expect(grabber.ids).To(Equal(ids))
			Expect(marked).To(Equal(ids))
			// A person picked it, so no stalled replacement may swap it.
			Expect(grabber.automatic).To(BeFalse())
		},
		Entry("one episode", 2, downloadrecord.ScopeEpisode, []uint32{2}),
		Entry("a season pack", 0, downloadrecord.ScopeSeason, []uint32{1, 2}),
	)
	It(
		"marks the episodes of a grab whose request has ended",
		func(ctx SpecContext) {
			ended, end := context.WithCancel(ctx)
			end()
			app := newAPIKeyApp()
			for _, id := range []uint32{1, 2} {
				app.store.EXPECT().MarkEpisodeDownloading(mock.Anything, id).
					RunAndReturn(func(ctx context.Context, _ uint32) (bool, error) {
						Expect(ctx.Err()).NotTo(HaveOccurred())
						return true, nil
					}).Once()
			}
			New(Deps{Store: app.store}).markGrabbedEpisodes(ended, []uint32{1, 2})
		},
	)
	It("leaves the episodes wanted when the grab fails", func(ctx SpecContext) {
		// The store expects no MarkEpisodeDownloading.
		_, session, choice := chooseRelease(
			ctx,
			2,
			&scopeGrabber{err: errors.New("refused")},
		)
		res, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name: "start_series_download", Arguments: choice,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.IsError).To(BeTrue())
	})
	It(
		"limits selections to the same show, season and aired missing episodes",
		func() {
			now := time.Now()
			show := &ent.TVShow{ID: 12}
			season := &ent.Season{Number: 1}
			show.Edges.Seasons = []*ent.Season{season}
			for i := range 4 {
				season.Edges.Episodes = append(
					season.Edges.Episodes,
					&ent.Episode{
						ID:      uint32(i + 1),
						Number:  uint16(i + 1),
						Status:  episode.StatusWanted,
						AirDate: now.Add(-time.Hour),
					},
				)
			}
			season.Edges.Episodes[2].Status = episode.StatusAvailable
			season.Edges.Episodes[3].AirDate = now.Add(time.Hour)
			Expect(
				tvTargets(show, tvRelease{12, 1, 0}, now),
			).To(Equal([]uint32{1, 2}))
			Expect(tvTargets(show, tvRelease{12, 1, 2}, now)).To(Equal([]uint32{2}))
			for _, bad := range []tvRelease{{13, 1, 1}, {12, 2, 1}, {12, 1, 3}, {12, 1, 4}} {
				Expect(tvTargets(show, bad, now)).To(BeEmpty())
			}
		},
	)
})

func TestTVChoices(t *testing.T) {
	now := time.Now()
	movies := releaseChoices{entries: map[string]releaseChoice{}}
	tv := releaseChoices{entries: map[string]releaseChoice{}}
	entry := releaseChoice{
		userID:   1,
		tv:       tvRelease{ID: 2, Season: 1},
		episodes: []uint32{5},
	}
	id, _ := tv.offer(entry, now)
	if _, ok := movies.consume(id, 1, now); ok {
		t.Fatal("movie")
	}
	if _, ok := tv.consume(id, 2, now); ok {
		t.Fatal("wrong user")
	}
	if _, ok := tv.consume(id, 1, now); !ok {
		t.Fatal("missing")
	}
	if _, ok := tv.consume(id, 1, now); ok {
		t.Fatal("replayed")
	}
	id, _ = tv.offer(entry, now)
	if _, ok := tv.consume(id, 1, now.Add(10*time.Minute)); ok {
		t.Fatal("expired")
	}
}
