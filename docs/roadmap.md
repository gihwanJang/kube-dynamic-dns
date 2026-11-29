# Roadmap

Implementation status and remaining work.

- [x] `RecordService` use cases (create, read, update, delete with validation)
- [x] Target and attachment use cases
- [x] Pluggable health checks (HTTP/HTTPS/TCP/gRPC) with periodic execution
- [x] DNS provider port (`DNSProvider`) and Cloudflare record CRUD
- [x] Sync: apply `Record.ServingTargets()` to DNS provider records (managed-marker based, fail-open, dry-run)
- [x] Sync immediately after health checks (`Reconciler`)
- [x] History (records changes, health transitions, and DNS sync; querying; retention)
- [x] Additional DNS provider adapters (`adapter/dns/route53`, `google`, `azure`, shared `rrset` layer)
- [x] REST API (records, targets, attachments, health checks, history, DNS records, manual sync; Bearer authentication)
- [x] OpenAPI 3.1 specification (tests keep it in sync with the actual API)
- [x] User authentication (sessions, API tokens), role-based authorization (admin/editor/viewer), and actor tracking in history
- [x] Web management UI (React + Vite, embedded in the binary)
- [x] Sync status exposure (web UI, `GET /dns/status`, Prometheus `/metrics`)
- [ ] OIDC (SSO) login
- [x] Web UI tests (100% Vitest component test coverage, Playwright E2E)
- [x] 100% test coverage (`scripts/coverage.sh`)
