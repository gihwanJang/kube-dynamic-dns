# Documentation

Design and feature documentation for kube-dynamic-dns. For an introduction and getting started, see the [root README](../README.md).

## Design

- [Architecture](architecture.md): tech stack, hexagonal (Ports & Adapters) structure, startup flow, directory layout
- [Domain model and use cases](domain.md): Record, Target, ProviderRecord, repository ports, `internal/app` use cases
- [Database](database.md): SQLite connection settings, schema, migrations

## Features

- [Health checks and the reconcile loop](health-check.md): HTTP/HTTPS/TCP/gRPC checks, execution rules, adding a new check kind, `Reconciler`
- [DNS providers](dns-providers.md): Cloudflare, AWS Route 53, Google Cloud DNS, Azure DNS
- [DNS sync](dns-sync.md): sync rules, safety rules, sync status and Prometheus metrics
- [History](history.md): recorded events, querying, retention
- [Authentication and authorization](auth.md): users and roles, sessions and API tokens
- [Web UI](web-ui.md): management console

## Operations and development

- [Configuration](configuration.md): environment variables and `.env` files
- [REST API](api.md): authentication, endpoints, request and response formats, examples
- [Deployment](../deploy/README.md): container image, Kubernetes deployment
- [Development guide](development.md)
- [Releasing](releasing.md): version tags, container images, binaries: running locally, testing
- [Roadmap](roadmap.md)

## Community

- [Contributing](../CONTRIBUTING.md)
- [Governance](../GOVERNANCE.md)
- [Maintainers](../MAINTAINERS.md)
- [Security policy](../SECURITY.md)
- [Code of conduct](../CODE_OF_CONDUCT.md)
