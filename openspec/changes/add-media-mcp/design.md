## Context

Streamline runs locally on an Intel Mac mini. The intended storage flow downloads to the internal disk, transfers the completed payload to the external SSD, and makes the imported file visible in Jellyfin.

## Goals / Non-Goals

Support an explicit release choice and queue controls in chat using one Go binary. Keep the current download/import pipeline and make no changes to the production library during development. Playback stays in Jellyfin.

## Decisions

- Mount Streamable HTTP at `/api/v1/mcp`. Start disabled and inherit API authentication and admin authorization. Use a stateless transport initially. Poll through the queue and persisted download history.
- Call existing REST handlers directly inside the process. Resolve titles through TMDB, join them to library IDs, and require confirmation to register a new movie. Insert the movie with monitoring disabled so RSS cannot dispatch a release before selection.
- Provide each displayed option an opaque, short-lived selection ID bound to the authenticated user. The tool accepts the ID and explicit confirmation. Indexer URLs and handles stay server-side. The 10 GB cap is checked against the indexed size before presentation and dispatch. GrabLimited checks both v1 and v2 file sizes before admission. It rejects unresolvable magnets and sends the verified bytes to the downloader.
- Return structured data alongside text and serve the release selector as an embedded MCP Apps resource. Buttons call tools through the chat host.
- Record readiness only when Jellyfin returns the matching playable item. Completion delivery belongs to a durable application event and a notifier. Consider MCP resource subscriptions for connected clients and MCP Tasks only if a client needs protocol-level task handles.
- Test internal-to-external migration separately. If the external volume is absent or a copy fails, retain the source and permit retries. Verify continued seeding from the external path before switching away from the current downloader.

## Risks / Trade-offs

- Search, grab and the queue use existing identifiers. A consumed choice requires a fresh search if the grab fails or the service restarts.
- MCP Apps rendering varies by host. Validate with a real host before opening the upstream PR.
