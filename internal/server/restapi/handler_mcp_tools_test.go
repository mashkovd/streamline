package restapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/datahearth/streamline/internal/auth"
)

// The reference is what the media MCP endpoint served when it was introduced.
// A client in front of it pins the whole list and refuses a server whose list
// differs, so a change here is a breaking change: agree on it first, then
// replace the file with the indented result of tools/list.
var _ = Describe(
	"Media MCP tool list",
	Label("unit", "server", "media-mcp"),
	func() {
		It("is served exactly as it was pinned once writing is allowed", func() {
			handler := New(Deps{}).MediaMCPHandler(true)
			var sessionID string
			post := func(body string) string {
				GinkgoHelper()
				req := httptest.NewRequest(
					http.MethodPost,
					"/api/v1/mcp",
					strings.NewReader(body),
				)
				req = req.WithContext(auth.ContextWithClaims(
					req.Context(), &auth.Claims{Role: "admin", UserID: 1}))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Accept", "application/json, text/event-stream")
				if sessionID != "" {
					req.Header.Set("Mcp-Session-Id", sessionID)
				}
				out := httptest.NewRecorder()
				handler.ServeHTTP(out, req)
				Expect(
					out.Code,
				).To(BeElementOf(http.StatusOK, http.StatusAccepted), out.Body.String())
				if id := out.Header().Get("Mcp-Session-Id"); id != "" {
					sessionID = id
				}
				return out.Body.String()
			}
			post(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{` +
				`"protocolVersion":"2025-06-18","capabilities":{},` +
				`"clientInfo":{"name":"test","version":"1"}}}`)
			post(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
			answer := post(
				`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
			)

			// Compared as served, not decoded: key order and escapes count too.
			if _, data, ok := strings.Cut(answer, "data: "); ok {
				answer = data
			}
			var message struct {
				Result json.RawMessage `json:"result"`
			}
			Expect(json.Unmarshal([]byte(answer), &message)).To(Succeed(), answer)
			var got bytes.Buffer
			Expect(json.Indent(&got, message.Result, "", "  ")).To(Succeed())
			got.WriteByte('\n')

			want, err := os.ReadFile("testdata/mcp_tools.golden")
			Expect(err).NotTo(HaveOccurred())
			Expect(got.String()).To(Equal(string(want)))
		})
	},
)
