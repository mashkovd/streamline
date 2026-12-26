## 1. Initial implementation

- [x] Mount and protect the opt-in MCP route.
- [x] Implement movie release browsing/confirmation and download queue controls.
- [x] Embed the release selection MCP App and provide a text fallback.
- [x] Test protocol, permissions, size cap and replay rejection.
- [x] Serve only reading tools until `server.media_mcp_writes` is on.

## 2. End-to-end acceptance

- [x] Resolve new titles and confirm unmonitored library registration before browsing releases.
- [x] Validate strict payload sizing, including metadata prefetch failure and multi-file totals.
- [x] Exercise download, pause, resume and cross-volume copy with a generated video. Verify the source remains available.
- [x] Check the embedded picker in a sandboxed browser frame with a simulated host.
- [x] Look up retained download history and verify movie readiness against a Jellyfin fixture.
- [ ] Validate the MCP App in a real chat host.
- [ ] Verify playback against a real Jellyfin instance and deliver durable completion notifications. Reassess subscriptions or MCP Tasks.
- [x] Exercise the MCP tests on upstream main at e8ddbfa with the dependency conflict resolved.
- [ ] Run full CI and validate the remaining integrations before opening the upstream PR.
