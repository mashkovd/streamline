package restapi

import (
	"github.com/datahearth/streamline/ent"
	"github.com/datahearth/streamline/ent/episode"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"testing"
	"time"
)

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
