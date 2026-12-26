package download

import (
	"bytes"
	"context"
	"errors"
	"iter"

	"github.com/anacrolix/torrent/metainfo"
)

var ErrPayloadSize = errors.New(
	"torrent payload exceeds the limit or its size cannot be verified",
)

// verifyPayload replaces a magnet with the inspected bytes. Passing the magnet
// on would allow the client to resolve different metadata after the check.
func verifyPayload(
	ctx context.Context,
	client Client,
	src *TorrentSource,
	limit int64,
) (int64, error) {
	if src.Magnet != "" {
		fetcher, ok := client.(MagnetMetadataFetcher)
		if !ok {
			return 0, ErrPayloadSize
		}
		raw, err := fetcher.FetchMagnetMetadata(ctx, src.Magnet)
		if err != nil {
			return 0, ErrPayloadSize
		}
		src.Bytes, src.Magnet = raw, ""
	}
	if len(src.Bytes) == 0 || len(src.Bytes) > MaxTorrentFileSize {
		return 0, ErrPayloadSize
	}
	mi, err := metainfo.Load(bytes.NewReader(src.Bytes))
	if err != nil {
		return 0, ErrPayloadSize
	}
	info, err := mi.UnmarshalInfo()
	if err != nil || info.MetaVersion < 0 || info.MetaVersion > 2 ||
		(len(info.Files) > 0 && info.Length != 0) {
		return 0, ErrPayloadSize
	}
	// A hybrid can be opened by either kind of client. Check both lists,
	// including padding, and reserve space for the larger representation.
	var size int64
	if info.HasV1() {
		size, err = boundedSize(info.UpvertedV1Files(), limit)
		if err != nil {
			return 0, err
		}
	}
	if info.HasV2() {
		if info.PieceLength <= 0 || info.FileTree.Validate() != nil {
			return 0, ErrPayloadSize
		}
		v2, err := boundedSize(info.UpvertedFilesIter(), limit)
		if err != nil {
			return 0, err
		}
		size = max(size, v2)
	}
	if size == 0 {
		return 0, ErrPayloadSize
	}
	return size, nil
}

func boundedSize(files iter.Seq[metainfo.FileInfo], limit int64) (int64, error) {
	var total int64
	for file := range files {
		if file.Length < 0 || file.Length > limit-total {
			return 0, ErrPayloadSize
		}
		total += file.Length
	}
	if total == 0 {
		return 0, ErrPayloadSize
	}
	return total, nil
}
