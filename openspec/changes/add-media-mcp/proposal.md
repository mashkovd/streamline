## Why

A chat client should be able to show download choices, start the release the user selects and report its status. A native MCP route keeps the search, downloader and importer in one Streamline process on macOS.

## What Changes

- Add an opt-in authenticated Streamable HTTP endpoint to the Streamline binary.
- Expose movie release browsing and selection, download status and pause/resume. Show release options in an MCP App with a text fallback.
- Require explicit selection of a search result and apply a 10 GB cap for this workflow.
- Assess durable completion notifications and optional MCP subscriptions after the basic flow works. Download and import continue independently of the chat connection.

## Capabilities

### New Capabilities

- `media-mcp`: Authenticate chat clients and control movie downloads through Streamline.

### Modified Capabilities

None.

## Impact

The existing REST operations, download manager and importer remain the source of truth. The deployed media server continues to provide playback.
