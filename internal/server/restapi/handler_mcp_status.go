package restapi

import (
	"context"
	"errors"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/datahearth/streamline/ent"
	"github.com/datahearth/streamline/ent/downloadrecord"
	"github.com/datahearth/streamline/internal/config"
	"github.com/datahearth/streamline/internal/mediaserver"
)

type mcpStatusInput struct {
	DownloadID uint32 `json:"download_id" jsonschema:"Download ID returned by start_movie_download or item ID from download_queue"`
}

func (s *Server) mcpDownloadStatus(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input mcpStatusInput,
) (*mcp.CallToolResult, any, error) {
	rec, err := s.store.FindDownloadRecordByID(ctx, input.DownloadID)
	if ent.IsNotFound(err) {
		return nil, nil, errors.New("download not found or history expired")
	}
	if err != nil || rec == nil {
		return nil, nil, errors.New("could not read download history")
	}
	result := map[string]any{
		"download_id": rec.ID,
		"title":       rec.Title,
		"status":      rec.Status,
		"updated_at":  rec.UpdateTime,
	}
	if rec.Status == downloadrecord.StatusCompleted && rec.ImportedAt != nil {
		result["imported_at"] = rec.ImportedAt
		result["jellyfin"] = moviePlaybackStatus(ctx, rec)
	}
	return mcpMediaResult(result)
}

func moviePlaybackStatus(ctx context.Context, rec *ent.DownloadRecord) string {
	var servers []config.MediaServerEntry
	for _, server := range config.EnabledMediaServers() {
		if server.ServerType == "jellyfin" {
			servers = append(servers, server)
		}
	}
	if len(servers) == 0 {
		return "not_configured"
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	movie, err := rec.QueryMovie().WithMediaFiles().Only(ctx)
	if ent.IsNotFound(err) {
		return "not_applicable"
	}
	if err != nil {
		return "unknown"
	}
	var paths []string
	for _, f := range movie.Edges.MediaFiles {
		paths = append(paths, f.Path)
	}
	status := "not_ready"
	for _, server := range servers {
		j := mediaserver.NewJellyfin(server.Host, server.APIKey)
		ready, err := j.MovieReady(ctx, movie.TmdbID, paths, server.PathMappings)
		if err != nil {
			status = "unknown"
			continue
		}
		if ready {
			return "ready"
		}
	}
	return status
}
