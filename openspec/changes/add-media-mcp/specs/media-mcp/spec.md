## ADDED Requirements

### Requirement: Authenticated MCP endpoint
Streamline SHALL expose a disabled-by-default MCP endpoint and require an authenticated administrator when enabled.

#### Scenario: Anonymous access
- **WHEN** a caller without authenticated admin credentials calls the endpoint
- **THEN** it cannot use media tools or read app resources

### Requirement: Writing is a separate choice
While `server.media_mcp_writes` is off, the default, the server SHALL serve only tools declared as reading. A tool that is not declared SHALL count as writing.

#### Scenario: Call a writing tool on a reading endpoint
- **WHEN** an administrator calls a tool that is not declared as reading while writes are off
- **THEN** the server refuses before any effect, names the setting, and leaves the tool out of the list

#### Scenario: Writes allowed
- **WHEN** writes are on
- **THEN** the server serves the complete pinned tool list

### Requirement: Explicit movie release choice
The MCP server SHALL present release options for a managed movie and SHALL dispatch only the confirmed choice identified by a short-lived ID belonging to the caller.

#### Scenario: View options and choose one
- **WHEN** an admin browses releases for a movie in the library and confirms one of the results
- **THEN** Streamline dispatches that result and returns its dispatch status

#### Scenario: Oversized result
- **WHEN** a result is larger than 10,000,000,000 bytes or its size is unknown
- **THEN** MCP does not offer or dispatch it

### Requirement: Download queue control
An authenticated administrator SHALL be able to view queue status and pause or resume a single item.

#### Scenario: Pause and inspect a download
- **WHEN** an administrator pauses a queue item by ID and reads the queue
- **THEN** Streamline reports the state returned by its download manager

### Requirement: MCP App release selector
The movie release tool SHALL link to an embedded MCP Apps resource and include text usable by clients without Apps support.

#### Scenario: Chat with MCP Apps support
- **WHEN** the chat host loads the resource
- **THEN** it can display release choices and call the selection tool on a user click

### Requirement: Movie registration
The server SHALL resolve titles and require separate confirmation for registration and dispatch.

#### Scenario: Register a new title
- **WHEN** the user confirms a TMDB movie
- **THEN** the server returns a library ID and disables monitoring on creation, preserving any existing movie's settings

#### Scenario: Misreported payload
- **WHEN** the selected torrent metadata is unavailable or its file sizes exceed 10,000,000,000 bytes
- **THEN** the server refuses dispatch before adding the torrent to a client

### Requirement: Follow completed downloads
The server SHALL expose retained download history by download ID.

#### Scenario: Jellyfin is still scanning
- **WHEN** import has completed but Jellyfin has no playable source matching the TMDB ID and a registered media path
- **THEN** the tool reports the import separately and does not claim playback readiness
