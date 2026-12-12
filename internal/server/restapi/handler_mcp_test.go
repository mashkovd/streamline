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
	"github.com/datahearth/streamline/internal/auth"
	"github.com/datahearth/streamline/internal/download"
	downloadmocks "github.com/datahearth/streamline/internal/download/mocks"
	"github.com/datahearth/streamline/internal/indexer"
)

var _ = Describe("Media MCP", Label("unit", "server", "media-mcp"), func() {
	It("requires an authenticated administrator", func() {
		handler := (&Server{}).MediaMCPHandler()
		for _, claims := range []*auth.Claims{nil, {Role: "admin"}, {Role: "member", UserID: 2}} {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", nil)
			if claims != nil {
				req = req.WithContext(auth.ContextWithClaims(req.Context(), claims))
			}
			out := httptest.NewRecorder()
			handler.ServeHTTP(out, req)
			Expect(out.Code).To(Equal(http.StatusForbidden))
		}
	})

	It("binds choices to their owner, expires them and allows one consumption", func() {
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
	})

	It("discovers tools, loads the app and calls queue controls over Streamable HTTP", func(ctx SpecContext) {
		downloads := downloadmocks.NewMockDownloader(GinkgoT())
		downloads.EXPECT().Queue(mock.Anything).Return(download.QueueSnapshot{
			Items: []download.QueueEntry{{
				RecordID: 5, Title: "Test release", Status: "downloading", Progress: 0.5,
				Movie: &ent.Movie{ID: 2, Title: "Test movie"},
			}},
		}, nil).Once()
		downloads.EXPECT().PauseQueueItem(mock.Anything, uint32(5)).Return(nil).Once()
		downloads.EXPECT().ResumeQueueItem(mock.Anything, uint32(5)).Return(nil).Once()
		session := connectMediaMCP(ctx, New(Deps{Downloads: downloads}))

		tools, err := session.ListTools(ctx, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(tools.Tools).To(HaveLen(4))
		resource, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: releasePickerURI})
		Expect(err).NotTo(HaveOccurred())
		Expect(resource.Contents).To(HaveLen(1))
		Expect(resource.Contents[0].MIMEType).To(Equal(appMIME))
		Expect(resource.Contents[0].Text).To(ContainSubstring("start_movie_download"))

		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "download_queue"})
		Expect(err).NotTo(HaveOccurred())
		Expect(result.IsError).To(BeFalse())
		Expect(result.Content[0].(*mcp.TextContent).Text).To(ContainSubstring("Test release"))
		for _, action := range []string{"pause", "resume"} {
			result, err = session.CallTool(ctx, &mcp.CallToolParams{
				Name: "control_download", Arguments: map[string]any{"id": 5, "action": action},
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(result.IsError).To(BeFalse())
		}
	})

	It("offers only eligible results and dispatches the confirmed choice once", func(ctx SpecContext) {
		app := newAPIKeyApp()
		movie := &ent.Movie{ID: 5, Title: "Test Movie", TmdbID: 550}
		app.movies.EXPECT().Get(mock.Anything, uint32(5)).Return(movie, nil).Twice()
		app.indexers.EXPECT().SearchMovie(mock.Anything, mock.Anything, mock.Anything, uint32(550), "").
			Return([]indexer.SearchResult{
				{Title: "Test Movie 1080p", Download: "magnet:?xt=urn:btih:abc123", Size: maxMCPRelease},
				{Title: "Too large", Size: maxMCPRelease + 1},
				{Title: "Unknown size"},
			}, nil).Once()
		app.store.EXPECT().ListReleaseGrabs(mock.Anything, uint32(5), uint32(0), mock.Anything, mock.Anything).
			Return(nil, nil).Once()
		app.downloads.EXPECT().Grab(mock.Anything, mock.MatchedBy(func(result indexer.SearchResult) bool {
			return result.Download == "magnet:?xt=urn:btih:abc123" && result.Size == maxMCPRelease
		}), uint32(5)).Return(&ent.DownloadRecord{ID: 14}, nil).Once()
		session := connectMediaMCP(ctx, New(Deps{
			Movies: app.movies, Indexers: app.indexers, Store: app.store, Downloads: app.downloads,
		}))

		result, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name: "search_movie_releases", Arguments: map[string]any{"movie_id": 5},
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
				Name:      "start_movie_download",
				Arguments: map[string]any{"choice_id": options.Releases[0].ID, "confirm": attempt.confirm},
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(result.IsError).To(Equal(attempt.wantError))
		}
	})
})

func connectMediaMCP(ctx SpecContext, server *Server) *mcp.ClientSession {
	GinkgoHelper()
	handler := server.MediaMCPHandler()
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := auth.ContextWithClaims(r.Context(), &auth.Claims{Role: "admin", UserID: 1})
		handler.ServeHTTP(w, r.WithContext(ctx))
	}))
	DeferCleanup(httpServer.Close)
	client := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: httpServer.URL, DisableStandaloneSSE: true,
	}, nil)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(session.Close)
	return session
}
