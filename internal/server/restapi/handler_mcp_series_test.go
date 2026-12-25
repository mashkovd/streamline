package restapi

import (
	"context"
	"encoding/json"
	"github.com/datahearth/streamline/ent"
	"github.com/datahearth/streamline/ent/downloadrecord"
	"github.com/datahearth/streamline/ent/episode"
	"github.com/datahearth/streamline/internal/download"
	"github.com/datahearth/streamline/internal/indexer"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/stretchr/testify/mock"
	"testing"
	"time"
)

// scopeGrabber keeps what the context of a TV grab says about it.
type scopeGrabber struct {
	download.Downloader
	scope     downloadrecord.Scope
	ids       []uint32
	automatic bool
}

func (g *scopeGrabber) GrabTVLimited(
	ctx context.Context,
	_ indexer.SearchResult,
	ids []uint32,
	_ int64,
) (*ent.DownloadRecord, error) {
	g.scope, g.ids, g.automatic = download.ScopeOf(ctx), ids, download.IsAutomatic(ctx)
	return &ent.DownloadRecord{ID: 3}, ctx.Err()
}

var _ = Describe("Series MCP", Label("unit", "media-mcp"), func() {
	It("refuses missing confirmation without dispatch", func(ctx SpecContext) {
		session := connectMediaMCP(ctx, New(Deps{}))
		for name, args := range map[string]map[string]any{
			"add_series_to_library": {"tvdb_id": 12, "confirm": false},
			"start_series_download": {"choice_id": "x", "confirm": false},
		} {
			res, e := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
			Expect(e).NotTo(HaveOccurred())
			Expect(res.IsError).To(BeTrue())
		}
	})
	DescribeTable("files a grab under the scope its release covers",
		func(ctx SpecContext, episodeNumber int, want downloadrecord.Scope) {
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
			found := []indexer.SearchResult{{
				Title: "Example S01 1080p", Download: "magnet:?xt=urn:btih:abc123", Size: 5,
			}}
			app.tvshows.EXPECT().Get(mock.Anything, uint32(12)).Return(show, nil)
			// The show has no TVDB id: the search runs on its titles alone.
			args := map[string]any{"series_id": 12, "season": 1}
			ids := []uint32{1, 2}
			if episodeNumber > 0 {
				args["episode"], ids = episodeNumber, []uint32{uint32(episodeNumber)}
				app.indexers.EXPECT().SearchEpisode(
					mock.Anything, mock.Anything, mock.Anything, uint32(0), "",
					uint16(1), uint16(episodeNumber), mock.Anything,
				).Return(found, 0, nil).Once()
			} else {
				app.indexers.EXPECT().SearchSeason(
					mock.Anything, mock.Anything, mock.Anything, uint32(0), "", uint16(1),
				).Return(found, nil).Once()
				app.store.EXPECT().SeasonEpisodeCounts(mock.Anything, mock.Anything).
					Return(nil, nil).Maybe()
			}
			app.store.EXPECT().ListReleaseGrabs(
				mock.Anything, uint32(0), uint32(12), mock.Anything, mock.Anything,
			).Return(nil, nil).Once()
			grabber := &scopeGrabber{}
			session := connectMediaMCP(ctx, New(Deps{
				TVShows: app.tvshows, Indexers: app.indexers,
				Store: app.store, Downloads: grabber,
			}))
			call := func(tool string, args map[string]any) string {
				GinkgoHelper()
				res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
				Expect(err).NotTo(HaveOccurred())
				raw := res.Content[0].(*mcp.TextContent).Text
				Expect(res.IsError).To(BeFalse(), raw)
				return raw
			}
			var options struct {
				Releases []mcpReleaseOption `json:"releases"`
			}
			Expect(json.Unmarshal([]byte(call("search_series_releases", args)), &options)).To(Succeed())
			Expect(options.Releases).To(HaveLen(1))
			call("start_series_download", map[string]any{
				"choice_id": options.Releases[0].ID, "confirm": true,
			})
			Expect(grabber.scope).To(Equal(want))
			Expect(grabber.ids).To(Equal(ids))
			// A person picked it, so no stalled replacement may swap it.
			Expect(grabber.automatic).To(BeFalse())
		},
		Entry("one episode", 2, downloadrecord.ScopeEpisode),
		Entry("a season pack", 0, downloadrecord.ScopeSeason),
	)
	It("limits selections to the same show, season and aired missing episodes", func() {
		now := time.Now()
		show := &ent.TVShow{ID: 12}
		season := &ent.Season{Number: 1}
		show.Edges.Seasons = []*ent.Season{season}
		for i := range 4 {
			season.Edges.Episodes = append(season.Edges.Episodes, &ent.Episode{ID: uint32(i + 1), Number: uint16(i + 1), Status: episode.StatusWanted, AirDate: now.Add(-time.Hour)})
		}
		season.Edges.Episodes[2].Status = episode.StatusAvailable
		season.Edges.Episodes[3].AirDate = now.Add(time.Hour)
		Expect(tvTargets(show, tvRelease{12, 1, 0}, now)).To(Equal([]uint32{1, 2}))
		Expect(tvTargets(show, tvRelease{12, 1, 2}, now)).To(Equal([]uint32{2}))
		for _, bad := range []tvRelease{{13, 1, 1}, {12, 2, 1}, {12, 1, 3}, {12, 1, 4}} {
			Expect(tvTargets(show, bad, now)).To(BeEmpty())
		}
	})
})

func TestTVChoices(t *testing.T) {
	now := time.Now()
	movies := releaseChoices{entries: map[string]releaseChoice{}}
	tv := releaseChoices{entries: map[string]releaseChoice{}}
	entry := releaseChoice{userID: 1, tv: tvRelease{ID: 2, Season: 1}, episodes: []uint32{5}}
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
