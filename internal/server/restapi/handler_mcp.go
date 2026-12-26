package restapi

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/datahearth/streamline/internal/auth"
	"github.com/datahearth/streamline/internal/download"
	"github.com/datahearth/streamline/internal/indexer"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	releasePickerURI = "ui://streamline/release-picker.html"
	appMIME          = "text/html;profile=mcp-app"
	maxMCPRelease    = 10_000_000_000
	maxMCPChoices    = 512
)

//go:embed mcp_release_picker.html
var releasePickerHTML string

type releaseChoice struct {
	tv        tvRelease
	episodes  []uint32
	tvdb      uint32
	tmdbTV    uint32
	userID    uint32
	movieID   ResourceID
	release   SearchResult
	expiresAt time.Time
}

type releaseChoices struct {
	mu      sync.Mutex
	entries map[string]releaseChoice
}

func (c *releaseChoices) offer(choice releaseChoice, now time.Time) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, entry := range c.entries {
		if !now.Before(entry.expiresAt) {
			delete(c.entries, id)
		}
	}
	if len(c.entries) >= maxMCPChoices {
		return "", false
	}
	id := rand.Text()
	choice.expiresAt = now.Add(10 * time.Minute)
	c.entries[id] = choice
	return id, true
}

func (c *releaseChoices) consume(
	id string,
	userID uint32,
	now time.Time,
) (releaseChoice, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	choice, ok := c.entries[id]
	if !ok || choice.userID != userID || !now.Before(choice.expiresAt) {
		return releaseChoice{}, false
	}
	delete(c.entries, id)
	return choice, true
}

type mcpReleaseOption struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	Size       int64   `json:"size_bytes"`
	Seeders    uint32  `json:"seeders"`
	Resolution *string `json:"resolution,omitempty"`
	Indexer    *string `json:"indexer,omitempty"`
}

type mcpMovieInput struct {
	MovieID ResourceID `json:"movie_id" jsonschema:"Streamline library movie ID"`
}

type mcpChoiceInput struct {
	ChoiceID string `json:"choice_id" jsonschema:"ID of the release selected from search_movie_releases"`
	Confirm  bool   `json:"confirm"   jsonschema:"True only after the user has explicitly selected this release"`
}

type mcpQueueInput struct {
	ID     ResourceID `json:"id"     jsonschema:"Queue entry ID"`
	Action string     `json:"action" jsonschema:"Either pause or resume"`
}

type mcpQueueItem struct {
	ID       uint32           `json:"id"`
	Title    string           `json:"title"`
	Status   QueueEntryStatus `json:"status"`
	Progress float64          `json:"progress"`
	Speed    *int64           `json:"download_speed,omitempty"`
	ETA      *int64           `json:"eta,omitempty"`
}

// MediaMCPHandler uses the same authenticated request context and operation
// implementations as the REST API. It is mounted only when explicitly enabled.
// Without writes it serves mcpReadingTools alone; an administrator is required
// either way.
func (s *Server) MediaMCPHandler(writes bool) http.Handler {
	server := mcp.NewServer(&mcp.Implementation{Name: "streamline-media"}, nil)
	choices := &releaseChoices{entries: make(map[string]releaseChoice)}
	s.registerMCPMovies(server)
	s.registerMCPSeries(server)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "download_status",
		Description: "Look up a download_id even after it leaves the active queue. For imported movies, check whether Jellyfin can play a library file.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, s.mcpDownloadStatus)
	nonDestructive := false
	if writes {
		server.AddResource(&mcp.Resource{
			URI: releasePickerURI, Name: "Release picker", MIMEType: appMIME,
		}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{
				{URI: releasePickerURI, MIMEType: appMIME, Text: releasePickerHTML},
			}}, nil
		})
	} else {
		// The picker only serves to start a download, so it goes too.
		server.AddReceivingMiddleware(mcpReadingOnly)
	}
	mcp.AddTool(server, &mcp.Tool{
		Name:        "search_movie_releases",
		Description: "Find eligible releases for a movie already in Streamline. Show the options and let the user choose before starting a download.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		Meta:        mcp.Meta{"ui": map[string]any{"resourceUri": releasePickerURI}},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input mcpMovieInput) (*mcp.CallToolResult, any, error) {
		response, err := s.SearchMovie(
			indexer.WithUncategorizedMovies(ctx),
			SearchMovieRequestObject{Id: input.MovieID},
		)
		if err != nil {
			return nil, nil, errors.New("release search failed, check the indexers")
		}
		results, ok := response.(SearchMovie200JSONResponse)
		if !ok {
			return nil, nil, errors.New(
				"movie release search failed; check the movie ID and indexers",
			)
		}
		options := make([]mcpReleaseOption, 0, min(len(results), 15))
		now := time.Now()
		userID := auth.ClaimsFromContext(ctx).UserID
		for _, result := range results {
			if !validMCPRelease(result) {
				continue
			}
			id, ok := choices.offer(releaseChoice{
				userID:  userID,
				movieID: input.MovieID,
				release: result,
			}, now)
			if !ok {
				if len(options) == 0 {
					return nil, nil, errors.New(
						"too many pending choices, try again in ten minutes",
					)
				}
				break
			}
			options = append(options, mcpReleaseOption{
				ID:         id,
				Title:      result.Title,
				Size:       result.Size,
				Seeders:    result.Seeders,
				Resolution: result.Resolution,
				Indexer:    result.Indexer,
			})
			if len(options) == 15 {
				break
			}
		}
		return mcpMediaResult(map[string]any{"releases": options})
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "start_movie_download",
		Description: "Start the release the user explicitly selected. Pass its choice ID and confirm=true after selection.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &nonDestructive},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input mcpChoiceInput) (*mcp.CallToolResult, any, error) {
		if !input.Confirm {
			return nil, nil, errors.New(
				"confirm the selected release before starting the download",
			)
		}
		choice, ok := choices.consume(
			input.ChoiceID,
			auth.ClaimsFromContext(ctx).UserID,
			time.Now(),
		)
		if !ok || !validMCPRelease(choice.release) {
			return nil, nil, errors.New(
				"release choice is invalid, expired or already used; search again",
			)
		}
		movie, err := s.movies.Get(ctx, choice.movieID)
		if err != nil || movie == nil {
			return nil, nil, errors.New("movie is no longer available")
		}
		release, err := toIndexerResult(&choice.release)
		if err != nil {
			return nil, nil, errors.New("release link unavailable, search again")
		}
		record, err := s.downloads.GrabLimited(ctx, release, movie.ID, maxMCPRelease)
		switch {
		case errors.Is(err, download.ErrPayloadSize):
			return nil, nil, errors.New(
				"cannot verify a payload of at most 10 GB, choose another release",
			)
		case errors.Is(err, download.ErrTorrentAlreadyExists):
			return nil, nil, errors.New(
				"release already exists in the download client",
			)
		case err != nil:
			//nolint:staticcheck // ST1005: Streamline is a name
			return nil, nil, errors.New(
				"Streamline could not dispatch the selected release, check the download client",
			)
		}
		return mcpMediaResult(map[string]any{
			"movie_id":      movie.ID,
			"download_id":   record.ID,
			"dispatched_at": time.Now().UTC(),
		})
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "download_queue",
		Description: "Get the active download queue with item IDs, status, progress, download speed and ETA.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		response, err := s.GetDownloadQueue(ctx, GetDownloadQueueRequestObject{})
		if err != nil {
			return nil, nil, err
		}
		queue, ok := response.(GetDownloadQueue200JSONResponse)
		if !ok {
			return nil, nil, errors.New("could not read the download queue")
		}
		items := make([]mcpQueueItem, 0, len(queue.Items))
		for _, entry := range queue.Items {
			items = append(items, mcpQueueItem{
				ID: entry.Id, Title: entry.Title, Status: entry.Status,
				Progress: entry.Progress, Speed: entry.DownloadSpeed, ETA: entry.Eta,
			})
		}
		return mcpMediaResult(
			map[string]any{"items": items, "refreshed_at": queue.RefreshedAt},
		)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "control_download",
		Description: "Pause or resume one download by ID from download_queue.",
		Annotations: &mcp.ToolAnnotations{
			DestructiveHint: &nonDestructive,
			IdempotentHint:  true,
		},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input mcpQueueInput) (*mcp.CallToolResult, any, error) {
		return s.mcpControlDownload(ctx, input)
	})
	mcpHTTP := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return server
	}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims := auth.ClaimsFromContext(r.Context())
		if claims == nil || claims.UserID == 0 || !auth.IsAdmin(r.Context()) {
			http.Error(
				w,
				"MCP requires an authenticated administrator",
				http.StatusForbidden,
			)
			return
		}
		mcpHTTP.ServeHTTP(w, r)
	})
}

// validMCPRelease also drops a release blocked for the title: the web search
// shows those with a badge, and an MCP option has no field to warn with.
func validMCPRelease(release SearchResult) bool {
	return release.Size > 0 && release.Size <= maxMCPRelease &&
		release.BlockedAt == nil &&
		(release.Rejected == nil || !*release.Rejected)
}

func (s *Server) mcpControlDownload(
	ctx context.Context,
	input mcpQueueInput,
) (*mcp.CallToolResult, any, error) {
	var response any
	var err error
	switch input.Action {
	case "pause":
		response, err = s.PauseQueueItem(
			ctx,
			PauseQueueItemRequestObject{Id: input.ID},
		)
	case "resume":
		response, err = s.ResumeQueueItem(
			ctx,
			ResumeQueueItemRequestObject{Id: input.ID},
		)
	default:
		return nil, nil, errors.New("action must be pause or resume")
	}
	if err != nil {
		return nil, nil, err
	}
	switch response.(type) {
	case PauseQueueItem204Response:
		return mcpMediaResult(map[string]any{"id": input.ID, "action": input.Action})
	case PauseQueueItem404JSONResponse, ResumeQueueItem404JSONResponse:
		return nil, nil, errors.New("download was not found")
	case PauseQueueItem409JSONResponse, ResumeQueueItem409JSONResponse:
		return nil, nil, errors.New("download is held for an import decision")
	default:
		return nil, nil, fmt.Errorf("could not %s the download", input.Action)
	}
}

func mcpMediaResult(value any) (*mcp.CallToolResult, any, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{
		StructuredContent: value,
		Content:           []mcp.Content{&mcp.TextContent{Text: string(raw)}},
	}, nil, nil
}
