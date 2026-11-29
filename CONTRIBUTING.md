# Contributing to kube-dynamic-dns

Thanks for your interest in contributing! Bug reports, documentation fixes, new health check kinds, and new DNS providers are all welcome.

By participating you agree to follow the [Code of Conduct](CODE_OF_CONDUCT.md). To report a security problem, follow [SECURITY.md](SECURITY.md) instead of opening an issue.

## Before you start

- For bugs, open an issue with the version or commit, your configuration (without secrets), and steps to reproduce.
- For larger changes (a new DNS provider, API or configuration changes, new dependencies), open an issue first to discuss the design. See [GOVERNANCE.md](GOVERNANCE.md).
- Read the [architecture](docs/architecture.md) overview. The code follows a hexagonal layout: `internal/domain` has no external dependencies, `internal/app` depends only on ports, and vendors live under `internal/adapter`.

## Development setup

Requirements: Go 1.27+, Node.js 20+ (for the web UI).

```bash
go run ./cmd/server               # dev server on http://localhost:58080
(cd web && npm ci && npm run dev) # web UI with hot reload
```

See the [development guide](docs/development.md) for details.

## Tests

All changes must keep the test suite green and **Go coverage at 100%**:

```bash
./scripts/coverage.sh             # Go unit, integration, and e2e tests + coverage
(cd web && npm test)              # web UI unit tests
```

- Tests live under `test/` (and `web/test/`) as external packages, so they exercise only the public API.
- Never call real cloud APIs in tests. Use the fake servers in `test/testutil` (Cloudflare, Route 53, Cloud DNS, Azure DNS) or add one.
- When you change the REST API, update [`api/openapi.yaml`](api/openapi.yaml); a contract test checks that the spec matches the server.
- CI ([`.github/workflows/ci.yml`](.github/workflows/ci.yml)) runs all of the above on every pull request: gofmt, `go vet`, `go mod tidy`, Go tests with 100% coverage, web type check and unit tests with 100% coverage, Playwright E2E tests against the real server, and a container image build. All jobs must pass before merging.

## Adding a DNS provider

1. If the provider manages records per value with IDs (like Cloudflare), implement `port.DNSProvider` directly.
2. If it manages record sets (name + type), implement `rrset.Backend` and wrap it with `rrset.New`. See [DNS providers](docs/dns-providers.md).
3. Add configuration in `internal/config`, wire it in `internal/bootstrap`, add a fake server in `test/testutil`, and document it in `docs/`.

## Pull requests

- Keep each pull request focused on one change and describe what and why.
- Format and vet the code: `gofmt -l .` must print nothing and `go vet ./...` must pass.
- Write commit messages in English, in the imperative mood ("Add Azure DNS provider").
- Update the documentation in `docs/` when behavior or configuration changes.
- Sign off your commits to certify the [Developer Certificate of Origin](https://developercertificate.org/): `git commit -s`.

By contributing, you agree that your contributions are licensed under the [Apache License 2.0](LICENSE).
