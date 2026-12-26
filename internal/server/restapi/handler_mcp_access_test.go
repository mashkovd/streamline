package restapi

import (
	"context"
	"encoding/json"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/stretchr/testify/mock"

	"github.com/datahearth/streamline/internal/download"
)

var _ = Describe(
	"Media MCP without writes",
	Label("unit", "server", "media-mcp"),
	func() {
		reading := []string{
			"download_queue", "download_status", "get_series_details",
			"search_movie_titles", "search_series_titles",
		}

		// pinned is every tool of the full list, by name, as it is served.
		pinned := func() map[string]string {
			GinkgoHelper()
			raw, err := os.ReadFile("testdata/mcp_tools.golden")
			Expect(err).NotTo(HaveOccurred())
			var list struct{ Tools []*mcp.Tool }
			Expect(json.Unmarshal(raw, &list)).To(Succeed())
			out := make(map[string]string, len(list.Tools))
			for _, tool := range list.Tools {
				text, err := json.Marshal(tool)
				Expect(err).NotTo(HaveOccurred())
				out[tool.Name] = string(text)
			}
			return out
		}

		It("lists the reading tools alone, each as it is pinned",
			func(ctx SpecContext) {
				session := connectMCPHandler(ctx, New(Deps{}).MediaMCPHandler(false))
				list, err := session.ListTools(ctx, nil)
				Expect(err).NotTo(HaveOccurred())
				want := pinned()
				names := make([]string, 0, len(list.Tools))
				for _, tool := range list.Tools {
					names = append(names, tool.Name)
					text, err := json.Marshal(tool)
					Expect(err).NotTo(HaveOccurred())
					Expect(string(text)).To(Equal(want[tool.Name]))
				}
				Expect(names).To(Equal(reading))
			})

		It("refuses every other tool before it does anything",
			func(ctx SpecContext) {
				// The mocks expect no call, so one that gets through fails.
				app := newAPIKeyApp()
				session := connectMCPHandler(ctx, New(Deps{
					Movies: app.movies, TVShows: app.tvshows, Store: app.store,
					Metadata: app.metadata, Indexers: app.indexers,
					Downloads: app.downloads,
				}).MediaMCPHandler(false))
				valid := map[string]map[string]any{
					"add_movie_to_library":   {"tmdb_id": 2, "confirm": true},
					"add_series_to_library":  {"tvdb_id": 2, "confirm": true},
					"control_download":       {"id": 5, "action": "pause"},
					"search_movie_releases":  {"movie_id": 5},
					"search_series_releases": {"series_id": 5, "season": 1},
					"start_movie_download":   {"choice_id": "x", "confirm": true},
					"start_series_download":  {"choice_id": "x", "confirm": true},
				}
				Expect(len(valid) + len(reading)).To(Equal(len(pinned())))
				for name, args := range valid {
					for _, args := range []map[string]any{args, nil} {
						result, err := session.CallTool(
							ctx, &mcp.CallToolParams{Name: name, Arguments: args})
						Expect(err).NotTo(HaveOccurred(), name)
						Expect(result.IsError).To(BeTrue(), name)
						Expect(result.Content[0].(*mcp.TextContent).Text).To(And(
							ContainSubstring(name),
							ContainSubstring("server.media_mcp_writes"),
						))
					}
				}
			})

		It("serves a reading tool", func(ctx SpecContext) {
			app := newAPIKeyApp()
			app.downloads.EXPECT().Queue(mock.Anything).
				Return(download.QueueSnapshot{}, nil).Once()
			session := connectMCPHandler(ctx,
				New(Deps{Downloads: app.downloads}).MediaMCPHandler(false))
			result, err := session.CallTool(
				ctx, &mcp.CallToolParams{Name: "download_queue"})
			Expect(err).NotTo(HaveOccurred())
			Expect(result.IsError).To(BeFalse())
		})

		It("does not serve the release picker", func(ctx SpecContext) {
			session := connectMCPHandler(ctx, New(Deps{}).MediaMCPHandler(false))
			_, err := session.ReadResource(
				ctx, &mcp.ReadResourceParams{URI: releasePickerURI})
			Expect(err).To(HaveOccurred())
		})

		It("takes a tool nobody declared for a writing one, whatever it hints",
			func(ctx SpecContext) {
				server := mcp.NewServer(&mcp.Implementation{Name: "test"}, nil)
				server.AddReceivingMiddleware(mcpReadingOnly)
				ran := false
				mcp.AddTool(server, &mcp.Tool{
					Name:        "added_later",
					Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
				}, func(
					context.Context, *mcp.CallToolRequest, struct{},
				) (*mcp.CallToolResult, any, error) {
					ran = true
					return &mcp.CallToolResult{}, nil, nil
				})
				near, far := mcp.NewInMemoryTransports()
				_, err := server.Connect(ctx, near, nil)
				Expect(err).NotTo(HaveOccurred())
				session, err := mcp.NewClient(
					&mcp.Implementation{Name: "test"}, nil).Connect(ctx, far, nil)
				Expect(err).NotTo(HaveOccurred())
				DeferCleanup(session.Close)

				list, err := session.ListTools(ctx, nil)
				Expect(err).NotTo(HaveOccurred())
				Expect(list.Tools).To(BeEmpty())
				result, err := session.CallTool(
					ctx, &mcp.CallToolParams{Name: "added_later"})
				Expect(err).NotTo(HaveOccurred())
				Expect(result.IsError).To(BeTrue())
				Expect(ran).To(BeFalse())
			})
	},
)
