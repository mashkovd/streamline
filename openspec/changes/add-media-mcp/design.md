## Context

Streamline runs as one self-hosted process. Downloads and the library may sit on different filesystems, and the library's may be absent for a while. A completed payload is then copied rather than linked, and the imported file becomes visible in the media server after its own scan.

## Goals / Non-Goals

Support an explicit release choice and queue controls in chat using one Go binary. Keep the current download/import pipeline and never test against a library in use. Playback stays in the media server.

## Decisions

- Mount Streamable HTTP at `/api/v1/mcp`. Start disabled and inherit API authentication and admin authorization. Enabled, serve only the tools declared as reading; `server.media_mcp_writes` opens the rest. The release searches count as writing: they store choices for a start tool and spend indexer searches. Use a stateless transport initially. Poll through the queue and persisted download history.
- Call existing REST handlers directly inside the process. Resolve titles through TMDB, join them to library IDs, and require confirmation to register a new movie. Insert the movie with monitoring disabled so RSS cannot dispatch a release before selection.
- Provide each displayed option an opaque, short-lived selection ID bound to the authenticated user. The tool accepts the ID and explicit confirmation. Indexer URLs and handles stay server-side. The 10 GB cap is checked against the indexed size before presentation and dispatch. GrabLimited checks both v1 and v2 file sizes before admission. It rejects unresolvable magnets and sends the verified bytes to the downloader.
- Return structured data alongside text and serve the release selector as an embedded MCP Apps resource. Buttons call tools through the chat host.
- Record readiness only when Jellyfin returns the matching playable item. Completion delivery belongs to a durable application event and a notifier. Consider MCP resource subscriptions for connected clients and MCP Tasks only if a client needs protocol-level task handles.
- Test an import across filesystems separately. If the library's volume is absent or a copy fails, retain the source and permit retries. Verify that seeding continues after the import.

## Risks / Trade-offs

- Search, grab and the queue use existing identifiers. A consumed choice requires a fresh search if the grab fails or the service restarts.
- MCP Apps rendering varies by host. Validate with a real host before opening the upstream PR.
