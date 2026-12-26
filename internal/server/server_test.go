package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/datahearth/streamline/internal/auth"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Server", Label("unit", "server"), func() {
	var (
		srv *Server
		ts  *httptest.Server
	)

	BeforeEach(func() {
		srv = New(Config{})
		ts = httptest.NewServer(srv.Router())
		DeferCleanup(func() { ts.Close() })
	})

	It("returns 404 on the disabled MCP endpoint", Label("media-mcp"), func() {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", nil)
		resp := httptest.NewRecorder()
		srv.Router().ServeHTTP(resp, req)
		Expect(resp.Code).To(Equal(http.StatusNotFound))
	})

	DescribeTable("serves the writing MCP tools only when the config allows them",
		Label("media-mcp"),
		func(writes bool, writingTool OmegaMatcher) {
			srv := New(Config{
				MediaMCPEnabled: true,
				MediaMCPWrites:  writes,
				AuthMiddleware: func(next http.Handler) http.Handler {
					return http.HandlerFunc(
						func(w http.ResponseWriter, r *http.Request) {
							next.ServeHTTP(w, r.WithContext(auth.ContextWithClaims(
								r.Context(),
								&auth.Claims{Role: "admin", UserID: 1},
							)))
						},
					)
				},
			})
			req := httptest.NewRequest(
				http.MethodPost, "/api/v1/mcp", strings.NewReader(
					`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			resp := httptest.NewRecorder()
			srv.Router().ServeHTTP(resp, req)

			Expect(resp.Code).To(Equal(http.StatusOK), resp.Body.String())
			Expect(resp.Body.String()).To(ContainSubstring(`"download_queue"`))
			Expect(resp.Body.String()).To(writingTool)
		},
		Entry("off", false, Not(ContainSubstring(`"start_movie_download"`))),
		Entry("on", true, ContainSubstring(`"start_movie_download"`)),
	)

	Describe("GET /health", func() {
		It("should return healthy status without auth", func() {
			resp, err := http.Get(ts.URL + "/health")
			Expect(err).NotTo(HaveOccurred())
			defer resp.Body.Close()

			Expect(resp.StatusCode).To(Equal(http.StatusOK))

			var body map[string]string
			err = json.NewDecoder(resp.Body).Decode(&body)
			Expect(err).NotTo(HaveOccurred())
			Expect(body["status"]).To(Equal("healthy"))
		})
	})

	// /health is registered before the auth middleware and answers without a
	// session, so it proves the headers come from the chain rather than from
	// any one handler.
	Describe("security headers", func() {
		It("should stamp every response, including pre-auth routes", func() {
			resp, err := http.Get(ts.URL + "/health")
			Expect(err).NotTo(HaveOccurred())
			defer resp.Body.Close()

			Expect(resp.Header.Get("Content-Security-Policy")).
				To(ContainSubstring("frame-ancestors 'none'"))
			Expect(resp.Header.Get("X-Frame-Options")).To(Equal("DENY"))
			Expect(resp.Header.Get("X-Content-Type-Options")).To(Equal("nosniff"))
			Expect(resp.Header.Get("Referrer-Policy")).To(Equal("same-origin"))
			Expect(resp.Header.Get("Strict-Transport-Security")).To(BeEmpty())
		})
	})
})
