// Package domain defines the core domain model of kube-dynamic-dns.
//
// This package does not depend on any particular DNS provider, storage, or web framework.
// The other layers (port, app, adapter) depend on this package, never the other way around.
//
// # Entities
//
//   - Record: a DNS record (Name, Type, Value, TTL). A Record has multiple Targets.
//   - Target: a single public IP a DNS record can point to. IPs are globally unique,
//     not owned by any Record, and shared across Records.
//
// Record and Target have an N:M relationship; the links are managed by the storage layer (record_targets).
//
// # Health checks
//
//   - HealthCheck: the spec for how to check a Target (http, https, tcp, grpc)
//   - Health: the Target's latest check status (unknown, healthy, unhealthy)
//
// The actual check implementations are provided by port.HealthChecker adapters.
// Target.IsServing excludes only unhealthy targets, and Record.ServingTargets selects the IPs to put in DNS.
//
// # Users and roles
//
//   - User: a web UI/API user. Passwords are stored only as hashes (PasswordHash).
//   - Role: admin > editor > viewer. Role.Allows decides whether a higher role includes a lower role's permissions.
//   - Session: a web login session (token hash, CSRF token, expiry time)
//   - APIToken: an API token issued by a user (token hash, expiry time). It acts with the issuing user's role.
//
// # Value types
//
//   - RecordType: A, AAAA, CNAME, MX, TXT, SRV, NS, PTR
//   - SourceKind: origin of a Target IP (k8s_node, load_balancer, external)
//   - HealthCheckKind: http, https, tcp, grpc
//   - HealthStatus: unknown, healthy, unhealthy
//
// # Example
//
// Exposing two K8s nodes running an Istio Gateway as an api.example.com A record:
//
//	rec := domain.NewRecord("api.example.com", domain.RecordTypeA, "", 300)
//	rec.Targets = append(rec.Targets,
//		*domain.NewTarget("203.0.113.10", domain.SourceKindK8sNode, "node-a"),
//		*domain.NewTarget("203.0.113.11", domain.SourceKindK8sNode, "node-b"),
//	)
//	if err := rec.Validate(); err != nil { ... }
package domain
