package api

import (
	"io"
	"net/http"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Media MCP", Label("e2e", "media-mcp"), func() {
	list := func(id identity) *http.Response {
		GinkgoHelper()
		req, err := http.NewRequest(
			http.MethodPost, baseURL+"/api/v1/mcp", strings.NewReader(
				`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
		Expect(err).NotTo(HaveOccurred())
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		id.apply(req)
		resp, err := httpClient.Do(req)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(resp.Body.Close)
		return resp
	}

	It("serves the writing tools the config allows, to an administrator", func() {
		resp := list(adminAuth)
		body, err := io.ReadAll(resp.Body)
		Expect(err).NotTo(HaveOccurred())
		Expect(resp.StatusCode).To(Equal(http.StatusOK), string(body))
		Expect(string(body)).To(ContainSubstring(`"start_movie_download"`))
	})

	It("is closed to everyone else", func() {
		Expect(list(anon).StatusCode).To(Equal(http.StatusUnauthorized))
		Expect(list(viewerSession).StatusCode).To(Equal(http.StatusForbidden))
	})
})
