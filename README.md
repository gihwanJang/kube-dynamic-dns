# kube-dynamic-dns

[![CI](https://github.com/gihwanJang/kube-dynamic-dns/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/gihwanJang/kube-dynamic-dns/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-Apache%202.0-blue)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)](go.mod)
[![Coverage](https://img.shields.io/badge/coverage-100%25-brightgreen)](scripts/coverage.sh)
[![OpenAPI](https://img.shields.io/badge/OpenAPI-3.1-6BA539?logo=openapiinitiative&logoColor=white)](api/openapi.yaml)

----

kube-dynamic-dns health-checks the public entry points of a Kubernetes environment (Istio Gateway nodes, load balancers, external servers) and keeps DNS records at your DNS provider in sync with the results.
Unhealthy IPs are removed from DNS and added back when they recover.

Supported DNS providers are Cloudflare, AWS Route 53, Google Cloud DNS, and Azure DNS.
It ships HTTP/HTTPS/TCP/gRPC health checks, change history, a REST API (with an OpenAPI spec), role-based authentication, a web UI, and Prometheus metrics in a single binary (embedded SQLite, no CGO).

Unlike [ExternalDNS](https://github.com/kubernetes-sigs/external-dns), which derives records from Kubernetes resources, kube-dynamic-dns decides which IPs to publish based on its own health checks, without relying on provider-specific features such as Route 53 health checks or Cloudflare Load Balancing.

----

## To start using kube-dynamic-dns

See [deploy/README.md](deploy/README.md) to deploy it on Kubernetes.

```bash
kubectl apply -k deploy/k8s
kubectl -n kube-dynamic-dns port-forward svc/kube-dynamic-dns 58080:80
```

- Environment variables and DNS provider settings: [docs/configuration.md](docs/configuration.md)
- Authentication, permissions, and limits per provider: [docs/dns-providers.md](docs/dns-providers.md)
- REST API: [docs/api.md](docs/api.md) (also served by the server at `GET /openapi.yaml`)

## To start developing kube-dynamic-dns

You need Go 1.27 or later. Building the web UI requires Node.js 20 or later.

```bash
git clone https://github.com/gihwanJang/kube-dynamic-dns
cd kube-dynamic-dns
go run ./cmd/server          # http://localhost:58080 (admin / dev-admin-password)
```

To build the web UI and the server together, and to run the tests:

```bash
./scripts/build.sh           # output: bin/kube-dynamic-dns
./scripts/coverage.sh        # all tests + coverage (fails below 100%)
```

See the [development guide](docs/development.md) for details and [CONTRIBUTING.md](CONTRIBUTING.md) before opening a pull request.

## Documentation

Design and feature documents live in [docs/](docs/README.md).

| Document | Contents |
|---|---|
| [Architecture](docs/architecture.md) | Tech stack, hexagonal architecture, startup flow, project structure |
| [Domain model and use cases](docs/domain.md) | Record, Target, ProviderRecord, repository ports, use cases |
| [Health checks and the reconcile loop](docs/health-check.md) | Check kinds, execution rules, `Reconciler` |
| [DNS providers](docs/dns-providers.md) | Cloudflare, Route 53, Cloud DNS, and Azure DNS adapters |
| [DNS sync](docs/dns-sync.md) | Safety rules, fail-open, dry-run, status and metrics |
| [History](docs/history.md) | Event kinds, queries, retention |
| [Authentication and authorization](docs/auth.md) | Users and roles, sessions and API tokens |
| [Web UI](docs/web-ui.md) | Admin screens |
| [Configuration](docs/configuration.md) | Environment variables |
| [Database](docs/database.md) | SQLite settings, schema, migrations |
| [REST API](docs/api.md) | Endpoints, request and response format, examples |
| [Development guide](docs/development.md) | Running locally, testing |
| [Releasing](docs/releasing.md) | Version tags, container images, binaries |

## Community

- [Contributing](CONTRIBUTING.md)
- [Code of conduct](CODE_OF_CONDUCT.md)
- [Security policy](SECURITY.md)
- [Governance](GOVERNANCE.md) and [maintainers](MAINTAINERS.md)

## Roadmap

See [docs/roadmap.md](docs/roadmap.md) for what is done and what is planned.

## License

kube-dynamic-dns is licensed under the [Apache License 2.0](LICENSE).
