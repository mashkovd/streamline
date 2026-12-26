package restapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/stretchr/testify/mock"

	"github.com/datahearth/streamline/ent"
	"github.com/datahearth/streamline/ent/downloadrecord"
	"github.com/datahearth/streamline/internal/auth"
	"github.com/datahearth/streamline/internal/download"
	downloadmocks "github.com/datahearth/streamline/internal/download/mocks"
	"github.com/datahearth/streamline/internal/indexer"
	"github.com/datahearth/streamline/internal/metadata"
)

var _ = Describe("Media MCP", Label("unit", "server", "media-mcp"), func() {
	It("requires an authenticated administrator", func() {
		for _, writes := range []bool{false, true} {
			handler := (&Server{}).MediaMCPHandler(writes)
			for _, claims := range []*auth.Claims{nil, {Role: "admin"}, {Role: "member", UserID: 2}} {
				req := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", nil)
				if claims != nil {
					req = req.WithContext(
						auth.ContextWithClaims(req.Context(), claims))
				}
				out := httptest.NewRecorder()
				handler.ServeHTTP(out, req)
				Expect(out.Code).To(Equal(http.StatusForbidden))
			}
		}
	})

	It(
		"binds choices to their owner, expires them and allows one consumption",
		func() {
			choices := &releaseChoices{entries: make(map[string]releaseChoice)}
			now := time.Now()
			id, ok := choices.offer(releaseChoice{userID: 1, movieID: 7}, now)
			Expect(ok).To(BeTrue())
			_, ok = choices.consume(id, 2, now)
			Expect(ok).To(BeFalse())
			choice, ok := choices.consume(id, 1, now)
			Expect(ok).To(BeTrue())
			Expect(choice.movieID).To(Equal(ResourceID(7)))
			_, ok = choices.consume(id, 1, now)
			Expect(ok).To(BeFalse())
			id, ok = choices.offer(releaseChoice{userID: 1}, now)
			Expect(ok).To(BeTrue())
			_, ok = choices.consume(id, 1, now.Add(10*time.Minute))
			Expect(ok).To(BeFalse())
		},
	)

	It(
		"discovers tools, loads the app and calls queue controls over Streamable HTTP",
		func(ctx SpecContext) {
			downloads := downloadmocks.NewMockDownloader(GinkgoT())
			downloads.EXPECT().Queue(mock.Anything).Return(download.QueueSnapshot{
				Items: []download.QueueEntry{
					{
						RecordID: 5,
						Title:    "Test release",
						Status:   "downloading",
						Progress: 0.5,
						Movie:    &ent.Movie{ID: 2, Title: "Test movie"},
					},
				},
			}, nil).Once()
			downloads.EXPECT().
				PauseQueueItem(mock.Anything, uint32(5)).
				Return(nil).
				Once()
			downloads.EXPECT().
				ResumeQueueItem(mock.Anything, uint32(5)).
				Return(nil).
				Once()
			session := connectMediaMCP(ctx, New(Deps{Downloads: downloads}))

			tools, err := session.ListTools(ctx, nil)
			Expect(err).NotTo(HaveOccurred())
			Expect(tools.Tools).To(HaveLen(12))
			resource, err := session.ReadResource(
				ctx,
				&mcp.ReadResourceParams{URI: releasePickerURI},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(resource.Contents).To(HaveLen(1))
			Expect(resource.Contents[0].MIMEType).To(Equal(appMIME))
			Expect(
				resource.Contents[0].Text,
			).To(ContainSubstring("start_movie_download"))

			result, err := session.CallTool(
				ctx,
				&mcp.CallToolParams{Name: "download_queue"},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.IsError).To(BeFalse())
			Expect(
				result.Content[0].(*mcp.TextContent).Text,
			).To(ContainSubstring("Test release"))
			for _, action := range []string{"pause", "resume"} {
				result, err = session.CallTool(ctx, &mcp.CallToolParams{
					Name:      "control_download",
					Arguments: map[string]any{"id": 5, "action": action},
				})
				Expect(err).NotTo(HaveOccurred())
				Expect(result.IsError).To(BeFalse())
			}
		},
	)

	It(
		"reports a completed record after it leaves the queue without leaking paths or hashes",
		func(ctx SpecContext) {
			app := newAPIKeyApp()
			now := time.Now()
			app.store.EXPECT().
				FindDownloadRecordByID(mock.Anything, uint32(7)).
				Return(&ent.DownloadRecord{
					ID:          7,
					Status:      downloadrecord.StatusCompleted,
					ImportedAt:  &now,
					SavePath:    "private",
					TorrentHash: "private",
				}, nil).
				Once()
			session := connectMediaMCP(ctx, New(Deps{Store: app.store}))
			result, err := session.CallTool(
				ctx,
				&mcp.CallToolParams{
					Name:      "download_status",
					Arguments: map[string]any{"download_id": 7},
				},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.IsError).To(BeFalse())
			raw := result.Content[0].(*mcp.TextContent).Text
			Expect(raw).To(ContainSubstring("completed"))
			Expect(raw).To(ContainSubstring("not_configured"))
			Expect(raw).NotTo(ContainSubstring("private"))
		},
	)

	It(
		"resolves library IDs and requires a separate confirmation to register a new title",
		func(ctx SpecContext) {
			app := newAPIKeyApp()
			app.metadata.EXPECT().
				SearchMovie(mock.Anything, "Example", uint16(2020)).
				Return([]metadata.MovieResult{
					{
						TMDBID: 1,
						Title:  "Existing",
					},
					{TMDBID: 2, Title: "New", Year: 2020},
				}, nil).
				Once()
			app.store.EXPECT().
				FindMoviesByTMDBIDs(mock.Anything, []uint32{1, 2}).
				Return([]*ent.Movie{{ID: 7, TmdbID: 1}}, nil).
				Once()
			app.movies.EXPECT().
				GetByTMDBID(mock.Anything, uint32(2)).
				Return(nil, nil).
				Once()
			app.movies.EXPECT().
				AddUnmonitored(mock.Anything, uint32(2)).
				Return(&ent.Movie{ID: 9, TmdbID: 2, Title: "New"}, nil).
				Once()
			session := connectMediaMCP(
				ctx,
				New(
					Deps{
						Metadata: app.metadata,
						Movies:   app.movies,
						Store:    app.store,
					},
				),
			)
			call := func(name string, args map[string]any, wantError bool) *mcp.CallToolResult {
				GinkgoHelper()
				res, err := session.CallTool(
					ctx,
					&mcp.CallToolParams{Name: name, Arguments: args},
				)
				Expect(err).NotTo(HaveOccurred())
				Expect(res.IsError).To(Equal(wantError))
				return res
			}
			call("search_movie_titles", map[string]any{"query": " "}, true)
			res := call(
				"search_movie_titles",
				map[string]any{"query": " Example ", "year": 2020},
				false,
			)
			var data struct{ Movies []mcpTitle }
			Expect(
				json.Unmarshal(
					[]byte(res.Content[0].(*mcp.TextContent).Text),
					&data,
				),
			).To(Succeed())
			Expect(data.Movies).To(HaveLen(2))
			Expect(data.Movies[0].MovieID).To(Equal(uint32(7)))
			Expect(*data.Movies[0].AlreadyAdded).To(BeTrue())
			Expect(data.Movies[1].AlreadyAdded).To(BeNil())
			args := map[string]any{
				"tmdb_id": data.Movies[1].TmdbId,
				"confirm": false,
			}
			call("add_movie_to_library", args, true)
			args["confirm"] = true
			registered := call("add_movie_to_library", args, false)
			Expect(
				registered.Content[0].(*mcp.TextContent).Text,
			).To(ContainSubstring(`"movie_id":9`))
		},
	)

	It("leaves out a release blocked for the title", func() {
		release := SearchResult{Title: "Rel.A", Size: 1}
		Expect(validMCPRelease(release)).To(BeTrue())
		release.BlockedAt = new(time.Now())
		Expect(validMCPRelease(release)).To(BeFalse())
	})

	It(
		"offers only eligible results and dispatches the confirmed choice once",
		func(ctx SpecContext) {
			app := newAPIKeyApp()
			movie := &ent.Movie{ID: 5, Title: "Test Movie", TmdbID: 550}
			app.movies.EXPECT().
				Get(mock.Anything, uint32(5)).
				Return(movie, nil).
				Twice()
			app.indexers.EXPECT().
				SearchMovie(mock.Anything, mock.Anything, mock.Anything, uint32(550), "").
				Return([]indexer.SearchResult{
					{
						Title:    "Test Movie 1080p",
						Download: "magnet:?xt=urn:btih:abc123",
						Size:     maxMCPRelease,
					},
					{Title: "Too large", Size: maxMCPRelease + 1},
					{Title: "Unknown size"},
				}, nil).
				Once()
			app.store.EXPECT().
				ListReleaseGrabs(mock.Anything, uint32(5), uint32(0), mock.Anything, mock.Anything).
				Return(nil, nil).
				Once()
			app.downloads.EXPECT().
				GrabLimited(mock.Anything, mock.MatchedBy(func(result indexer.SearchResult) bool {
					return result.Download == "magnet:?xt=urn:btih:abc123" &&
						result.Size == maxMCPRelease
				}), uint32(5), int64(maxMCPRelease)).
				Return(&ent.DownloadRecord{ID: 14}, nil).
				Once()
			session := connectMediaMCP(ctx, New(Deps{
				Movies:    app.movies,
				Indexers:  app.indexers,
				Store:     app.store,
				Downloads: app.downloads,
			}))

			result, err := session.CallTool(ctx, &mcp.CallToolParams{
				Name:      "search_movie_releases",
				Arguments: map[string]any{"movie_id": 5},
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(result.IsError).To(BeFalse())
			raw := result.Content[0].(*mcp.TextContent).Text
			Expect(raw).NotTo(ContainSubstring("magnet:"))
			var options struct {
				Releases []mcpReleaseOption `json:"releases"`
			}
			Expect(json.Unmarshal([]byte(raw), &options)).To(Succeed())
			Expect(options.Releases).To(HaveLen(1))
			Expect(options.Releases[0].Size).To(Equal(int64(maxMCPRelease)))

			for _, attempt := range []struct{ confirm, wantError bool }{{false, true}, {true, false}, {true, true}} {
				result, err = session.CallTool(ctx, &mcp.CallToolParams{
					Name: "start_movie_download",
					Arguments: map[string]any{
						"choice_id": options.Releases[0].ID,
						"confirm":   attempt.confirm,
					},
				})
				Expect(err).NotTo(HaveOccurred())
				Expect(result.IsError).To(Equal(attempt.wantError))
			}
		},
	)
})

// connectMediaMCP opens a session with every tool served.
func connectMediaMCP(ctx SpecContext, server *Server) *mcp.ClientSession {
	GinkgoHelper()
	return connectMCPHandler(ctx, server.MediaMCPHandler(true))
}

func connectMCPHandler(
	ctx SpecContext,
	handler http.Handler,
) *mcp.ClientSession {
	GinkgoHelper()
	httpServer := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := auth.ContextWithClaims(
				r.Context(),
				&auth.Claims{Role: "admin", UserID: 1},
			)
			handler.ServeHTTP(w, r.WithContext(ctx))
		}),
	)
	DeferCleanup(httpServer.Close)
	client := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: httpServer.URL, DisableStandaloneSSE: true,
	}, nil)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(session.Close)
	return session
}
