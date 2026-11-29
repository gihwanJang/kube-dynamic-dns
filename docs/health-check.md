# Health checks and the reconcile loop

How targets are health-checked, and the periodic loop that runs health checks → DNS sync → history pruning together.

## Health checks

Each target specifies **how it should be checked** (`domain.HealthCheck`), and the actual implementation for each kind is provided by a pluggable adapter (`port.HealthChecker`), following the strategy pattern. `HealthService` does not know about specific kinds; it looks up the implementation matching `Kind` in a registry (`port.HealthCheckers`) and runs it.

```
TargetService.SetHealthCheck(id, spec) ──▶ targets.health_check (JSON)
                                                     │
HealthService.CheckAll / Run(interval) ──────────────┘
   └─ registry[spec.Kind].Check(ctx(timeout), ip, spec)
         ├─ http / https ─▶ HTTPChecker  (status code)
         ├─ tcp          ─▶ TCPChecker   (connection succeeds)
         └─ grpc         ─▶ GRPCChecker  (grpc.health.v1 SERVING)
   └─ result ─▶ targets.health_status / checked_at / message
```

### Check kinds and spec fields

| `Kind` | Healthy when | Fields used |
|---|---|---|
| `http` | Status code of `GET http://IP:Port/Path`. Without `ExpectedStatus`, 200–399 is healthy. Redirects are not followed | `Path` (default `/`), `ExpectedStatus`, `Host` |
| `https` | Same as `http`, over TLS | Above + `InsecureSkipVerify` |
| `tcp` | A TCP connection to `IP:Port` succeeds | None |
| `grpc` | `grpc.health.v1.Health/Check` returns `SERVING` | `Service` (empty means the whole server), `TLS`, `Host` (authority and SNI), `InsecureSkipVerify` |

Common fields: `Port` (required), `Timeout` (0 means 5 seconds).

`Host` is used as the HTTP Host header, the TLS SNI, and the gRPC `:authority`. For host-routed targets such as an Istio Gateway, requesting by IP alone returns 404 or fails certificate verification, so set `Host`.

Example: check Istio Gateway nodes on the Istio status port

```go
targets.SetHealthCheck(ctx, targetID, &domain.HealthCheck{
    Kind: domain.HealthCheckHTTP,
    Port: 15021,
    Path: "/healthz/ready",
})
```

### Execution rules

- History (`target.health_changed`) is recorded **only when the health status changes**, not on every check.
- `CheckAll` checks only targets that have a spec, up to 8 at a time. A failed check is stored as `unhealthy` rather than returned as an error; the returned error covers only read and write failures.
- An unregistered kind or an invalid stored IP is stored as `unhealthy`.
- Results of checks interrupted by context cancellation (for example, on shutdown) are not stored.
- The server runs checks through the `Reconciler` every `HEALTH_CHECK_INTERVAL` (default 30 seconds, `0` disables), and **runs DNS sync as soon as the checks finish**. It runs once immediately on startup.

### Adding a new check kind

1. Add a constant to `domain.HealthCheckKind` and register it in `IsValid()`. If the kind needs field rules, add them to `HealthCheck.Validate()`.
2. Implement `port.HealthChecker` in `internal/adapter/healthcheck`.
3. Add `Kind → implementation` to the `healthcheck.Default()` registry.

`HealthService` and the repositories need no changes. To replace the default implementations, inject a different registry in `bootstrap.Run`.

## Reconcile loop (`Reconciler`)

Every `HEALTH_CHECK_INTERVAL`, one cycle runs the following steps **in order**. Because health check results reach DNS within the same cycle, a failure is removed from DNS within at most one cycle (plus check time).

```
┌─────────────────── One cycle (HEALTH_CHECK_INTERVAL) ────────────────────┐
│ 1. HealthService.CheckAll  → save health_status, history on change       │
│ 2. SyncService.SyncAll     → apply to DNS provider, history per change   │  (when a DNS provider is configured)
│ 3. HistoryService.Prune    → delete history older than HISTORY_RETENTION │  (when retention > 0)
└──────────────────────────────────────────────────────────────────────────┘
```

- Errors in a step are logged and the next step still runs. For example, if some health check results fail to save, sync still proceeds with the results that were saved.
- `HEALTH_CHECK_INTERVAL=0` disables all three steps.
