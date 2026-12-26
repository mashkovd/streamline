package download

import (
	"math"
	"strings"

	"github.com/anacrolix/torrent/metainfo"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	dbmocks "github.com/datahearth/streamline/internal/db/mocks"
	"github.com/datahearth/streamline/internal/indexer"
	"github.com/datahearth/streamline/internal/testutil/configtest"
)

var _ = Describe(
	"Limited movie grabs",
	Label("unit", "downloads", "media-mcp"),
	func() {
		const limit int64 = 10_000_000_000
		It(
			"rejects underspecified, overflowing and oversized payloads before client admission",
			func(ctx SpecContext) {
				configtest.Setup(map[string]any{"download_clients": []map[string]any{
					{
						"name":         "embedded",
						"client_type":  "builtin",
						"download_dir": "/downloads",
						"enabled":      true,
					},
				}})
				client := &fakePrefetchClient{}
				manager := New(dbmocks.NewMockStore(GinkgoT()), client)
				result := indexer.SearchResult{
					Title:    "Fixture",
					Download: "magnet:?xt=urn:btih:deadbeef",
					Size:     1,
				}
				for _, raw := range [][]byte{
					nil, []byte("broken"), buildTorrentBytes(metainfo.Info{Name: "zero"}),
					buildTorrentBytes(metainfo.Info{Name: "large", Length: limit + 1}),
					buildTorrentBytes(metainfo.Info{Name: "multi", Files: []metainfo.FileInfo{{Length: limit}, {Length: 1}}}),
					buildTorrentBytes(metainfo.Info{Name: "overflow", Files: []metainfo.FileInfo{{Length: 1}, {Length: math.MaxInt64}}}),
					buildTorrentBytes(metainfo.Info{Name: "negative", Files: []metainfo.FileInfo{{Length: -1}, {Length: 2}}}),
					buildTorrentBytes(metainfo.Info{
						Name: "hybrid", Length: limit + 1, MetaVersion: 2, PieceLength: 16384,
						FileTree: metainfo.FileTree{Dir: map[string]metainfo.FileTree{"file": {File: metainfo.FileTreeFile{Length: 1, PiecesRoot: strings.Repeat("x", 32)}}}},
					}),
				} {
					client.fetchBytes = raw
					_, err := manager.GrabLimited(ctx, result, 1, limit)
					Expect(err).To(MatchError(ErrPayloadSize))
				}
				Expect(client.addTorrentCalls).To(BeZero())
				Expect(client.fetchCalls).To(Equal(8))
			},
		)
		It(
			"fails closed without prefetch and dispatches only verified bytes at the boundary",
			func(ctx SpecContext) {
				src := TorrentSource{Magnet: "magnet:?xt=urn:btih:deadbeef"}
				_, err := verifyPayload(ctx, &fakeSelectiveClient{}, &src, limit)
				Expect(err).To(MatchError(ErrPayloadSize))
				raw := buildTorrentBytes(metainfo.Info{Name: "ok", Length: limit})
				size, err := verifyPayload(
					ctx,
					&fakePrefetchClient{fetchBytes: raw},
					&src,
					limit,
				)
				Expect(err).NotTo(HaveOccurred())
				Expect(size).To(Equal(limit))
				Expect(src.Magnet).To(BeEmpty())
				Expect(src.Bytes).To(Equal(raw))
			},
		)
	},
)
