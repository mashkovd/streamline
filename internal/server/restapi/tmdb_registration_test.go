package restapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"

	"github.com/datahearth/streamline/ent"
	"github.com/datahearth/streamline/internal/db"
	"github.com/datahearth/streamline/internal/media/tvshow"
	"github.com/datahearth/streamline/internal/metadata"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type registrationStore struct {
	tvshow.Manager
	store *db.DB
}

func (s registrationStore) AddManualSeries(
	ctx context.Context,
	d *metadata.TVDetails,
) (*ent.TVShow, error) {
	return s.store.CreateTVShow(
		ctx,
		db.CreateTVShowParams{
			Title:       d.Title,
			Year:        d.Year,
			TmdbTvID:    d.TMDBTVID,
			Unmonitored: true,
		},
	)
}

var _ = Describe(
	"Series registration without TVDB",
	Label("unit", "media-mcp"),
	func() {
		It(
			"registers by TMDB and returns the same library ID on repeat search",
			func(ctx SpecContext) {
				fixtures := map[string]string{
					"/3/search/tv":              `{"results":[{"id":313463,"name":"Ева","first_air_date":"2023-01-01"}]}`,
					"/3/tv/313463/external_ids": `{"id":313463,"tvdb_id":null}`,
					"/3/tv/313463":              `{"id":313463,"name":"Ева","first_air_date":"2023-01-01","external_ids":{"tvdb_id":null},"seasons":[{"season_number":1}]}`,
					"/3/tv/313463/season/1":     `{"season_number":1,"episodes":[{"season_number":1,"episode_number":1},{"season_number":1,"episode_number":2},{"season_number":1,"episode_number":3}]}`,
				}
				upstream := httptest.NewServer(
					http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						w.Header().Set("Content-Type", "application/json")
						_, _ = w.Write([]byte(fixtures[r.URL.Path]))
					}),
				)
				DeferCleanup(upstream.Close)
				provider := metadata.NewTMDB()
				provider.BaseURL = upstream.URL
				client, err := db.Open(ctx, ":memory:")
				Expect(err).NotTo(HaveOccurred())
				DeferCleanup(client.Close)
				store := db.New(client)
				session := connectMediaMCP(
					ctx,
					New(
						Deps{
							Store:    store,
							Metadata: provider,
							TVShows:  registrationStore{store: store},
						},
					),
				)
				call := func(tool string, args map[string]any) string {
					res, err := session.CallTool(
						ctx,
						&mcp.CallToolParams{Name: tool, Arguments: args},
					)
					Expect(err).NotTo(HaveOccurred())
					Expect(res.IsError).To(BeFalse())
					raw, err := json.Marshal(res.StructuredContent)
					Expect(err).NotTo(HaveOccurred())
					return string(raw)
				}
				search := func() string { return call("search_series_titles", map[string]any{"query": "Ева"}) }
				Expect(search()).NotTo(ContainSubstring("series_id"))
				add := func() string {
					return call(
						"add_series_to_library",
						map[string]any{"tmdb_tv_id": 313463, "confirm": true},
					)
				}
				first := add()
				Expect(first).To(ContainSubstring(`"tmdb_tv_id":313463`))
				Expect(add()).To(Equal(first))
				Expect(search()).To(ContainSubstring(`"series_id":`))
			},
		)
	},
)
