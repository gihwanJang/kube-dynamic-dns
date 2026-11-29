# Development guide

How to run, build, and test locally.

## Running locally

### Requirements

- Go 1.27 or later (CGO not required)
- Node.js 20 or later to build the web UI

### Run

```bash
go run ./cmd/server
```

If `APP_ENV` is empty, it is treated as `dev`: the server reads `.env.dev` and starts on `http://localhost:58080`. On first run, `./data/app.db` is created and migrations are applied.

`.env.dev` contains a development `ADMIN_PASSWORD`, so when no users exist you can log in as `admin` / `dev-admin-password`. To use the web UI, build it first with `cd web && npm ci && npm run build`.

```bash
# Production: build the web UI and the server together
./scripts/build.sh            # output: bin/kube-dynamic-dns
APP_ENV=prod COOKIE_SECURE=true ADMIN_PASSWORD='<initial admin password>' ./bin/kube-dynamic-dns
```

### Health check

```bash
curl http://localhost:58080/healthz
# {"status":"ok","time":"2026-11-24T00:00:00Z","uptime":"1.23s"}
```

## Testing

Tests live in the `test/` directory, separate from production code. All tests are written as external packages (`xxx_test`) and verify behavior **through the public API only**.

```
test/
├── testutil/          # shared helpers (temp DB, failure trigger injection, env var isolation, free ports, fake Cloudflare/Route 53/Cloud DNS/Azure DNS API servers)
├── domain/            # Record/Target validation rules, IP normalization
├── config/            # config precedence, defaults, errors
├── app/               # use cases (real SQLite + fake HealthChecker and fake Cloudflare), incl. sync safety rules, history recording, reconcile loop, login lockout, sessions, tokens, admin protection
├── adapter/
│   ├── dns/cloudflare/ # CRUD, pagination, filters, proxying, and error handling against a fake Cloudflare server
│   ├── dns/rrset/     # shared RRSet layer (per-value IDs, comment registry, wildcards, rdata conversion)
│   ├── dns/route53/   # CRUD, pagination, alias exclusion, name escaping, and errors against a fake Route 53 server
│   ├── dns/google/    # CRUD, pagination, and errors against a fake Cloud DNS server (incl. service account token issuance)
│   ├── dns/azure/     # per-type conversion, client secret, Workload Identity, and errors against fake ARM and Entra ID servers
│   ├── healthcheck/   # checkers verified against real HTTP, HTTPS, TCP, and gRPC (plaintext and TLS) servers
│   ├── http/          # every REST API endpoint (success and 400/401/403/404/409/415/429/500/502/503), auth, CSRF, roles, web UI serving, OpenAPI contract checks
│   └── sqlite/        # repository CRUD, shared IPs, health columns, history query and pruning, users, sessions, tokens, error paths
├── bootstrap/         # bootstrap.Run startup, initial admin creation, graceful shutdown, startup failures
└── e2e/               # builds the real binary; SIGTERM shutdown, exit code 1 on config errors
```

```bash
# Run all tests
go test ./test/...

# Collect coverage (cmd/ + internal/ + web/; fails below 100%)
./scripts/coverage.sh
# output: coverage/coverage.out, coverage/coverage.html
```

- `coverage.sh` merges coverage from code exercised by tests with coverage from the server binary started by the e2e tests (`go build -cover`), so the `main` package is included. Change the threshold with the `MIN_COVERAGE` environment variable.
- Repository error paths are verified by injecting triggers (`RAISE(ABORT)`), corrupt data, and canceled contexts into a real SQLite database (`testutil.FailOn` and others).

### Web UI tests

Web UI tests live in `web/test/` and come in two layers.

```
web/test/
├── unit/              # component tests (Vitest + Testing Library, jsdom)
│   ├── server.ts      # fake API server that intercepts fetch ("METHOD /path" → response); unregistered requests fail the test
│   ├── render.tsx     # helper that renders the whole app, including router and auth, for a given role
│   ├── fixtures.ts    # test data: users, records, targets, etc.
│   └── *.test.ts(x)   # API client, hooks, login, routing, per-role views, per-page create/update/delete/error handling
└── e2e/               # E2E tests (Playwright + real Go server)
    ├── server.mjs     # builds the web UI and binary, then starts the server with an empty DB (port 58090, no Cloudflare)
    └── app.spec.ts    # failed login, user creation, records/IPs/health checks, viewer restrictions, API tokens, CSRF, password change, session revocation on deactivation
```

```bash
cd web
npm test                 # component tests
npm run test:coverage    # coverage (fails if src/ is below 100%; output: web/coverage/)
npm run test:e2e         # E2E (uses the installed Google Chrome)
npm run typecheck        # type-check the app and tests
```

- Component tests render pages with the same router and auth state as the real app, click and type as a user would, then check the request bodies sent and what is shown on screen. No network is used.
- E2E creates an empty DB under `web/.e2e/` (git-ignored), starts the server, and runs the scenarios in order. The health check target is the server itself (127.0.0.1), so no requests leave the machine. If you have already built, skip the build with `E2E_SKIP_BUILD=1`.
- In environments without Chrome, such as CI, run `npx playwright install chromium` and then `E2E_CHANNEL=chromium npm run test:e2e`. Change the port with `E2E_PORT`.
