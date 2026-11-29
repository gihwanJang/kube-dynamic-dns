# Architecture

The tech stack, layer structure, startup flow, and directory layout of kube-dynamic-dns.

## Tech stack

- **Go 1.27**
- **Gin**: HTTP web framework
- **SQLite** (`modernc.org/sqlite`, no CGO required): embedded database
- **Goose v3**: schema migrations (SQL files embedded in the binary)
- **caarlos0/env + godotenv + validator**: loading and validating configuration from environment variables
- **google/uuid**: entity identifiers
- **gRPC** (`google.golang.org/grpc`): health checks via the gRPC Health Checking Protocol
- **Cloudflare API v4**: DNS record management (called directly with `net/http`, no SDK)
- **AWS SDK for Go v2** (`service/route53`): Route 53 record management, using the default credential chain (IRSA, etc.)
- **Google Cloud DNS API v1 / Azure DNS REST API**: called directly with `net/http`; authentication via `golang.org/x/oauth2` (Application Default Credentials, Entra ID client credentials)
- **bcrypt** (`golang.org/x/crypto`): password hashing
- **React 19 + Vite + TypeScript** (`web/`): web management UI. The build output is embedded in the Go binary

## Architecture

The project follows a hexagonal (Ports & Adapters) architecture. Dependencies always point inward, from the outside (adapters) to the inside (domain).

```
                ┌───────────────────────────────────────────┐
                │  cmd/server (main): signal handling only  │
                │  internal/bootstrap (Composition Root):   │
                │  loads config, opens DB, injects deps,    │
                │  starts server, graceful shutdown         │
                └───────────────┬───────────────────────────┘
                                │ wires
        ┌───────────────────────┼────────────────────────────┐
        ▼                       ▼                            ▼
┌───────────────┐   ┌──────────────────────┐   ┌──────────────────┐ ┌──────────────────────┐
│ adapter/http  │   │         app          │   │  adapter/sqlite  │ │ adapter/healthcheck  │
│ Gin handlers  │──▶│ RecordService        │   │  Repository impl │ │ HTTP/HTTPS·TCP·gRPC  │
│ (Driving)     │   │ TargetService        │   │  (Driven)        │ │ Checker (Driven)     │
└───────────────┘   │ AssociationService   │   └────────┬─────────┘ └──────────┬───────────┘
                    │ HealthService        │            │ implements           │ implements
                    │ DNSRecordService     │            │                      │
                    │ SyncService          │            │                      │
                    │ HistoryService       │            │                      │
                    │ Reconciler (periodic)│            │                      │
                    └──────────┬───────────┘            ▼                      ▼
                               ▼            ┌─────────────────────────────────────────────┐
                               └───────────▶│ port: RecordRepository, TargetRepository,   │
                                            │       AssociationRepository, ErrNotFound,   │
                                            │       HealthChecker,                        │
                                            │       HealthCheckers (registry),            │
                                            │       DNSProvider ◀── adapter/dns/<vendor>  │
                                            │       HistoryRepository                     │
                                            └───────────────────┬─────────────────────────┘
                                                                ▼
                       ┌─────────────────────────────────────────┐
                       │  domain: Record, Target,                │
                       │          RecordType, SourceKind         │
                       │  (no external library or vendor deps)   │
                       └─────────────────────────────────────────┘
```

| Layer | Package | Role |
|---|---|---|
| Domain | `internal/domain` | Vendor-neutral DNS record and target entities and value types |
| Port | `internal/port` | Interfaces (repositories) the domain requires from the outside |
| Application | `internal/app` | Use cases: records, targets, associations, health checks, sync, history, authentication, and user management (see [Domain model and use cases](domain.md)) |
| Driving Adapter | `internal/adapter/http` | REST API (`/api/v1`), `/healthz`, web UI static files. Session and API token authentication, role checks, CSRF checks, security headers, error-to-status-code mapping, request/response DTOs. Depends only on the `app` layer |
| Web UI | `web/` | React + Vite SPA. `web/dist` is embedded in the binary with `go:embed` (`web.Dist()`) |
| Driven Adapter | `internal/adapter/sqlite` | SQLite connection, migrations, repository port implementations |
| Driven Adapter | `internal/adapter/healthcheck` | `HealthChecker` implementations for each check type and the default registry (`Default()`) |
| Driven Adapter | `internal/adapter/dns/<vendor>` | `DNSProvider` implementation per DNS vendor: `cloudflare`, `route53`, `google`, `azure`. RRSet-based vendors run on top of the shared `rrset` layer |
| Config | `internal/config` | Loads and validates the `.env` file and environment variables |
| Composition Root | `internal/bootstrap` | Wires components together, starts and stops the HTTP server (`Run(ctx)`) |
| Entry point | `cmd/server` | Turns SIGINT/SIGTERM into a context and calls `bootstrap.Run` |

### Startup flow (`bootstrap.Run`)

1. `config.Load()`: reads `.env.<APP_ENV>`, then `.env`, and parses and validates environment variables
2. Creates the Gin engine and configures trusted proxies (malformed IPs/CIDRs fail here)
3. `sqlite.Open()`: creates `DATA_DIR`, applies PRAGMAs (WAL, busy_timeout, foreign_keys, etc.), and automatically runs the embedded goose migrations
4. Injects repositories → use cases (`app.Services`) → `AppHandler`, in that order, and registers routes. If a DNS vendor (`DNS_PROVIDER`) is configured, also creates `DNSRecordService` and `SyncService` (only the credential settings are read; no API calls are made at startup)
   - If there are no users and `ADMIN_PASSWORD` is set, creates the first admin (`ADMIN_USERNAME`)
5. If `HEALTH_CHECK_INTERVAL > 0`, starts the periodic loop (`Reconciler`): health checks → DNS sync (when a DNS vendor is configured) → pruning old history
6. Starts the server on `:PORT`
7. On SIGINT/SIGTERM, stops the periodic loop, lets in-flight requests finish for up to 10 seconds, then exits (graceful shutdown)

## Project structure

```
.
├── api/
│   ├── openapi.yaml                     # REST API spec (OpenAPI 3.1), served at GET /openapi.yaml
│   └── spec.go                          # Embeds the spec
├── cmd/
│   └── server/
│       └── main.go                      # Entry point: handles signals, then calls bootstrap.Run
├── internal/
│   ├── domain/                          # Pure domain (no external dependencies except uuid)
│   │   ├── doc.go                       # Domain model overview
│   │   ├── user.go                      # User, Role, Session, APIToken, password rules
│   │   ├── health.go                    # HealthCheck (spec), Health (state), Kind/Status constants
│   │   ├── errors.go                    # ErrInvalid (domain rule violation)
│   │   ├── provider_record.go           # ProviderRecord (a single vendor record)
│   │   ├── event.go                     # Event (a single history entry), EventKind
│   │   ├── record.go                    # Record entity, Validate, CheckTarget, ServingTargets
│   │   ├── record_type.go               # RecordType constants, IsValid, UsesTargets
│   │   ├── target.go                    # Target entity, NewTarget, Validate, IsServing
│   │   └── source_kind.go               # SourceKind constants, IsValid
│   ├── port/                            # Repository interfaces
│   │   ├── errors.go                    # ErrNotFound, ErrConflict
│   │   ├── user_repository.go           # UserRepository, SessionRepository, APITokenRepository
│   │   ├── health_checker.go            # HealthChecker, HealthCheckers (registry)
│   │   ├── dns_provider.go              # DNSProvider, DNSRecordFilter
│   │   ├── history_repository.go        # HistoryRepository, HistoryFilter
│   │   ├── record_repository.go
│   │   ├── target_repository.go
│   │   └── association_repository.go
│   ├── app/
│   │   ├── services.go                  # Bundle of use cases (for injecting into adapters)
│   │   ├── record_service.go            # RecordService
│   │   ├── target_service.go            # TargetService
│   │   ├── association_service.go       # AssociationService
│   │   ├── health_service.go            # HealthService (checks, periodic runs)
│   │   ├── dns_record_service.go        # DNSRecordService (vendor record CRUD)
│   │   ├── sync_service.go              # SyncService (health check results → vendor sync)
│   │   ├── history_service.go           # HistoryService (history queries, pruning), history recording helpers
│   │   ├── reconciler.go                # Reconciler (periodic job: health checks → sync → history pruning)
│   │   ├── actor.go                     # WithActor/ActorFrom (requesting user → history actor)
│   │   ├── auth_service.go              # AuthService (login, sessions, API tokens, passwords, login lockout)
│   │   └── user_service.go              # UserService (user management, first admin)
│   ├── bootstrap/
│   │   └── bootstrap.go                 # Composition Root, Run(ctx), graceful shutdown
│   ├── adapter/
│   │   ├── dns/                         # DNS vendor adapters (implement port.DNSProvider)
│   │   │   ├── doc.go
│   │   │   ├── cloudflare/
│   │   │   │   └── client.go            # Cloudflare API v4
│   │   │   ├── rrset/
│   │   │   │   ├── provider.go          # Shared DNSProvider for RRSet vendors (per-value IDs, registry TXT Comment)
│   │   │   │   └── rdata.go             # Zone file rdata conversion (TXT quoting, trailing dot)
│   │   │   ├── route53/
│   │   │   │   └── client.go            # AWS Route 53 (AWS SDK v2)
│   │   │   ├── google/
│   │   │   │   └── client.go            # Google Cloud DNS API v1
│   │   │   └── azure/
│   │   │       └── client.go            # Azure DNS (ARM REST)
│   │   ├── healthcheck/
│   │   │   ├── doc.go                   # Package overview, Default() registry
│   │   │   ├── http.go                  # HTTPChecker (http/https)
│   │   │   ├── tcp.go                   # TCPChecker
│   │   │   └── grpc.go                  # GRPCChecker (grpc.health.v1)
│   │   ├── http/
│   │   │   ├── app_handler.go           # Route registration (grouped by role), body size limit
│   │   │   ├── auth.go                  # Auth middleware, CSRF, role checks, /auth/*, /users
│   │   │   ├── web.go                   # Web UI static files, SPA fallback, security headers
│   │   │   ├── errors.go                # Error → HTTP status mapping, common responses
│   │   │   ├── dto.go                   # Request/response DTOs
│   │   │   ├── records.go               # /records, association API
│   │   │   ├── targets.go               # /targets, health check API
│   │   │   ├── history.go               # /history
│   │   │   └── dns.go                   # /dns/records, /dns/sync
│   │   └── sqlite/
│   │       ├── sqlite.go                # Connection, PRAGMAs, goose migrations (Provider API)
│   │       ├── query.go                 # Shared helpers for transactions, queries, and scanning
│   │       ├── history_repository.go    # HistoryRepository implementation
│   │       ├── record_repository.go     # RecordRepository implementation
│   │       ├── target_repository.go     # TargetRepository implementation
│   │       ├── association_repository.go# AssociationRepository implementation
│   │       ├── user_repository.go       # User/Session/APIToken repository implementations
│   │       └── migrations/
│   │           ├── 000001_create_records_table.sql
│   │           ├── 000002_add_target_health.sql
│   │           ├── 000003_create_events_table.sql
│   │           ├── 000004_create_auth_tables.sql
│   │           └── 000005_add_user_locale.sql
│   └── config/
│       └── config.go                    # Loads and validates environment variables
├── web/                                 # Web UI (React + Vite + TypeScript)
│   ├── embed.go                         # Embeds dist in the binary (web.Dist())
│   ├── src/                             # api.ts (client, CSRF), auth.tsx (login state), i18n/ (locales, message tables), pages/ (one per screen)
│   ├── test/                            # Web UI tests (unit: Vitest, e2e: Playwright)
│   └── dist/                            # Build output (git-ignored, only .gitkeep is tracked)
├── test/                                # Tests (see "Testing" in development.md)
├── .github/                             # CI workflow (workflows/ci.yml) and Dependabot settings
├── scripts/
│   ├── build.sh                         # Builds the web UI and the server
│   └── coverage.sh                      # Aggregates coverage
├── deploy/                              # Kubernetes manifests and deployment guide
├── docs/                                # Design and feature docs
├── data/                                # SQLite files (git-ignored)
├── .env.dev                             # Development environment variables
├── Dockerfile                           # Multi-arch container image
├── LICENSE                              # Apache License 2.0
├── CONTRIBUTING.md, GOVERNANCE.md, MAINTAINERS.md, SECURITY.md, CODE_OF_CONDUCT.md
├── go.mod
└── go.sum
```
