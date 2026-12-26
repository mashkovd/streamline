package download

import (
	"errors"
	"testing"

	"github.com/datahearth/streamline/internal/indexer"
)

func TestTVPayloadBound(t *testing.T) {
	d := &download{}
	for _, size := range []int64{0, 11} {
		release := indexer.SearchResult{Size: size}
		_, e := d.GrabTVLimited(t.Context(), release, []uint32{1}, 10)
		if !errors.Is(e, ErrPayloadSize) {
			t.Fatal("limit")
		}
	}
}
