# Media MCP

Set `server.media_mcp_enabled: true` in the configuration file and restart Streamline. Connect a Streamable HTTP client to `/api/v1/mcp` with an administrator's full-scope `X-API-Key` or authenticated Bearer session. The endpoint requires an account-backed administrator even in trusted-network mode. Keep credentials in the client’s secret store.

## Reading and writing

On its own `server.media_mcp_enabled` only lets a client look. To let it change something, set the second key as well and restart:

```yaml
server:
  media_mcp_enabled: true
  media_mcp_writes: true
```

| `media_mcp_writes` | Tools |
| --- | --- |
| `false`, the default | `search_movie_titles`, `search_series_titles`, `get_series_details`, `download_queue`, `download_status` |
| `true` | Those, and `search_movie_releases`, `search_series_releases`, `add_movie_to_library`, `add_series_to_library`, `start_movie_download`, `start_series_download`, `control_download`, with the release picker |

While it is off, the other tools are missing from the list, and a client that calls one anyway gets an error naming the setting, before anything happens. The descriptions of the title searches still mention the tools that come next.

The two release searches count as writing. Each stores the choices it offers, which only a start tool can use, and each sends a search to your indexers, some of which limit how many you may make.

The administrator requirement is the same either way, and so is the full-scope key: a client only ever sends `POST` requests, which a read-only key is refused. `read_only` does not affect either key. It protects the configuration file, which no MCP tool writes.

> [!WARNING]
> The setting limits this endpoint, not the key. A full-scope administrator key can still change things through the REST API, so do not hand one to a client you do not trust.

A client that pins the tool list has to be set up again after you change `media_mcp_writes`.

> [!NOTE]
> Before this setting existed, `media_mcp_enabled` alone allowed writing. If you used that, set `media_mcp_writes: true` when you upgrade ([Upgrading](Upgrading#unreleased)).

## Choose a movie

Everything past the title search needs `media_mcp_writes`.

1. Call `search_movie_titles` with `query` and an optional `year`. TMDB supplies the titles. A result with `movie_id` is already in the library.
2. For a new title, show the title and year and ask before adding it. Call `add_movie_to_library` with `tmdb_id` and `confirm: true`. It returns the library’s `movie_id`. The new movie starts with monitoring off so scheduled searches cannot choose a release. Adding an existing title preserves its settings.
3. Call `search_movie_releases` with `movie_id`. For interactive movie searches, Prowlarr also queries Other (8000) to include trackers that omit movie categories. Check the title and year before choosing. The picker and the text fallback show up to 15 eligible results. Quality rejections, unknown sizes and sizes above 10,000,000,000 bytes are omitted.
4. Only after the user chooses a release, call `start_movie_download` with the option’s `id` as `choice_id` and `confirm: true`. The embedded MCP App does this on click through the host. IDs belong to one account, expire after ten minutes, and are consumed even if dispatch fails. Search again for a fresh ID.

The download manager checks the selected torrent’s metadata before admission and sends the same bytes to the client. A magnet requires a client that can fetch metadata before adding the torrent. If that fails, choose a release with a torrent file. The 10 GB limit applies to MCP dispatch. Normal automatic searches and manual grabs outside MCP use their own settings.

## Follow a download

Keep the returned `download_id`. The transfer runs independently of the chat.

- `download_queue` shows active items. With `media_mcp_writes`, call `control_download` with an item’s `id` and `action` set to `pause` or `resume`.
- `download_status` takes `download_id` and reads the persisted record until history is pruned. It can report a hold, failure or completed import after the item leaves the queue. Review a held import in Streamline.
- For a completed import, `jellyfin: ready` means at least one enabled Jellyfin server reports a playable source with the matching TMDB ID and a mapped library file path. This checks movie availability across its editions. `not_ready` means no match yet, `unknown` indicates a lookup failure, `not_configured` means no enabled Jellyfin server, and `not_applicable` means the record has no movie.

The endpoint is stateless. Poll for status. It does not send chat notifications. For imports to another volume, use `library.import_mode: copy` to keep the source available for seeding. A hard link needs both directories on the same filesystem.
