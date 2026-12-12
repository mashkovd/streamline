## 1. Initial implementation

- [x] Mount and protect the opt-in MCP route.
- [x] Implement movie release browsing/confirmation and download queue controls.
- [x] Embed the release selection MCP App and provide a text fallback.
- [x] Test protocol, permissions, size cap and replay rejection.

## 2. End-to-end acceptance

- [ ] Resolve new titles and confirm library registration before browsing releases.
- [ ] Validate strict payload sizing and the MCP App in a real chat host.
- [ ] Exercise download, pause, resume and cross-volume import with a lawful fixture on Intel macOS.
- [ ] Confirm Jellyfin readiness and deliver a durable completion notification. Reassess the need for subscriptions or MCP Tasks.
- [ ] Verify against the intended upstream base, run relevant CI and prepare the upstream PR.
