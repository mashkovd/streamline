# Media MCP

Enable `server.media_mcp_enabled: true` in the configuration file and restart Streamline. Connect a Streamable HTTP client to `/api/v1/mcp` with an administrator's full-scope `X-API-Key` or authenticated Bearer session. The endpoint requires an account-backed administrator even when Streamline uses trusted-network mode.

- `search_movie_releases` lists options for a movie already in the library. It omits results rejected by the quality profile, those with unknown size and those reported to be over 10 GB.
- `start_movie_download` starts a confirmed option by its short-lived choice ID.
- `download_queue` and `control_download` report queue state and pause or resume one job.

The release search returns structured options and text. MCP Apps clients can also request the bundled HTML picker. The picker sends the selected ID through the client's MCP connection, so it needs no credentials of its own.

This version uses a stateless MCP connection. A download runs in Streamline's download manager as usual, including after the chat disconnects. Use the queue tool to check progress.
