package download

import (
	"errors"
	"github.com/datahearth/streamline/internal/indexer"
	"testing"
)

func TestTVPayloadBound(t *testing.T) {
	d := &download{}
	for _, size := range []int64{0, 11} {
		if _, e := d.GrabTVLimited(t.Context(), indexer.SearchResult{Size: size}, []uint32{1}, 10); !errors.Is(e, ErrPayloadSize) {
			t.Fatal("limit")
		}
	}
}
