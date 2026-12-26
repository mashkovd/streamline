package restapi

import (
	"context"
	"errors"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	moviesvc "github.com/datahearth/streamline/internal/media/movie"
	"github.com/datahearth/streamline/internal/metadata"
)

type mcpTitleInput struct {
	Query string `json:"query"          jsonschema:"Movie title to look up on TMDB"`
	Year  uint16 `json:"year,omitempty" jsonschema:"Optional release year"`
}

type mcpRegisterInput struct {
	TMDBID  uint32 `json:"tmdb_id" jsonschema:"TMDB ID of the movie selected by the user"`
	Confirm bool   `json:"confirm" jsonschema:"True only after explicit approval to add this movie to the library"`
}

type mcpTitle struct {
	TMDBMovieResult
	MovieID uint32 `json:"movie_id,omitempty"`
}

func (s *Server) registerMCPMovies(server *mcp.Server) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "search_movie_titles",
		Description: "Find movies by title and optional year. Use movie_id for search_movie_releases. For a new title ask the user before calling add_movie_to_library with tmdb_id.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input mcpTitleInput) (*mcp.CallToolResult, any, error) {
		query := strings.TrimSpace(input.Query)
		if query == "" || len(query) > 512 || input.Year > 9999 {
			return nil, nil, errors.New(
				"provide a movie title up to 512 bytes and optionally a release year",
			)
		}
		results, err := s.metadata.SearchMovie(ctx, query, input.Year)
		if err != nil {
			return nil, nil, errors.New(
				"movie search failed, check TMDB configuration",
			)
		}
		results = results[:min(len(results), 15)]
		ids := make([]uint32, len(results))
		for i, r := range results {
			ids[i] = r.TMDBID
		}
		existing, err := s.store.FindMoviesByTMDBIDs(ctx, ids)
		if err != nil {
			return nil, nil, errors.New("could not check the movie library")
		}
		library := make(map[uint32]uint32, len(existing))
		for _, m := range existing {
			library[m.TmdbID] = m.ID
		}
		items := make([]mcpTitle, 0, len(results))
		for _, r := range results {
			if r.TMDBID == 0 {
				continue
			}
			item := mcpTitle{
				Title:         r.Title,
				OriginalTitle: r.OriginalTitle,
				Year:          r.Year,
				TmdbId:        r.TMDBID,
				MovieID:       library[r.TMDBID],
			}
			if item.MovieID != 0 {
				item.AlreadyAdded = new(true)
			}
			if r.Overview != "" {
				item.Overview = &r.Overview
			}
			if url := metadata.PosterURL(r.PosterPath, "w185"); url != "" {
				item.PosterUrl = &url
			}
			items = append(items, item)
		}
		return mcpMediaResult(map[string]any{"movies": items})
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "add_movie_to_library",
		Description: "After the user approves a title, register it with monitoring off. Use the returned movie_id to search releases. Download requires a separate choice.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input mcpRegisterInput) (*mcp.CallToolResult, any, error) {
		if !input.Confirm {
			return nil, nil, errors.New(
				"confirm adding this movie to the library first",
			)
		}
		id := input.TMDBID
		if id == 0 {
			return nil, nil, errors.New("select a movie by its TMDB ID")
		}
		m, err := s.movies.GetByTMDBID(ctx, id)
		if err == nil && m == nil {
			m, err = s.movies.AddUnmonitored(ctx, id)
			if errors.Is(err, moviesvc.ErrMovieExists) {
				m, err = s.movies.GetByTMDBID(ctx, id)
			}
		}
		if errors.Is(err, moviesvc.ErrNoQualityProfile) {
			return nil, nil, errors.New(
				"configure a default movie quality profile first",
			)
		}
		if err != nil || m == nil {
			return nil, nil, errors.New("could not register the movie, search again")
		}
		return mcpMediaResult(
			map[string]any{
				"id":        m.ID,
				"movie_id":  m.ID,
				"title":     m.Title,
				"tmdb_id":   m.TmdbID,
				"year":      m.Year,
				"monitored": m.Monitored,
			},
		)
	})
}
