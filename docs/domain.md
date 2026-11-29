# Domain model and use cases

Vendor-neutral domain entities, repository ports, and application use cases.

## Domain model

A DNS record (`Record`) and the IPs it points to (`Target`) have an **N:M relationship**. A record can have multiple IPs, and an IP can be shared by multiple records. For example, `api.example.com` and `web.example.com` can both point to the same Istio Gateway node IP.

```
┌────────────────────┐        ┌──────────────────┐        ┌──────────────────────┐
│ Record             │ 1    N │ record_targets   │ N    1 │ Target               │
│ ────────────────── │────────│ ──────────────── │────────│ ──────────────────── │
│ ID     uuid        │        │ record_id        │        │ ID          uuid     │
│ Name   string      │        │ target_id        │        │ IP          string   │ (unique)
│ Type   RecordType  │        └──────────────────┘        │ SourceKind  enum     │
│ Value  string      │                                    │ SourceID    string   │
│ TTL    int         │                                    │ CreatedAt            │
│ CreatedAt/UpdatedAt│                                    └──────────────────────┘
│ Targets []Target   │
└────────────────────┘
```

### Record

A vendor-independent DNS record.

| Field | Description |
|---|---|
| `ID` | UUID |
| `Name` | FQDN (e.g. `api.example.com`) |
| `Type` | `RecordType` |
| `Value` | Type-specific data (CNAME target, MX priority, etc.). For A/AAAA, IPs are represented as `Targets` |
| `TTL` | In seconds, default 300 |
| `Targets` | IPs associated with this record |

- `NewRecord(name, type, value, ttl)`: creates a record with a UUID and creation/update timestamps (UTC)
- `Validate()` rules
  - `Name` is required, `Type` must be a supported `RecordType`, `TTL > 0`
  - Each Target must pass `Target.Validate()` and `CheckTarget()`
- `CheckTarget(t)`: checks whether this record can have the target (also used by the association use cases)
  - Only A/AAAA records can have `Targets`
  - Targets of an A record must be IPv4; targets of an AAAA record must be IPv6

### Target

A single public IP that a DNS record can point to. It is an independent entity, not owned by a `Record`, and its IP is globally unique.

| Field | Description |
|---|---|
| `IP` | Public IP address (unique) |
| `SourceKind` | Kind of IP source |
| `SourceID` | Source-specific identifier (e.g. K8s node name) |

| `HealthCheck` | Health check spec (`nil` means no checks) |
| `Health` | Latest check state (`unknown` / `healthy` / `unhealthy`, check time, failure reason) |

- `NewTarget(ip, kind, id)`: stores the IP in canonical form (e.g. `2001:DB8::1` → `2001:db8::1`). This prevents the same IP from being stored twice in different notations.
- `Validate()`: the IP must be parseable and in canonical form, `SourceKind` must be valid, and `HealthCheck`, if set, must be valid
- `IsServing()`: whether the IP may be included in DNS answers. **Only `unhealthy` is excluded.** Targets with no check configured or not yet checked (`unknown`) are included, so that all IPs don't drop out right after startup. `Record.ServingTargets()` returns the targets filtered by this rule.

### Value types

| Type | Values |
|---|---|
| `RecordType` | `A`, `AAAA`, `CNAME`, `MX`, `TXT`, `SRV`, `NS`, `PTR` |
| `SourceKind` | `k8s_node`, `load_balancer`, `external` |
| `HealthCheckKind` | `http`, `https`, `tcp`, `grpc` |
| `HealthStatus` | `unknown`, `healthy`, `unhealthy` |

### ProviderRecord

A single record that actually exists at a DNS vendor (Cloudflare, etc.). An internal `Record` can have multiple IPs (Targets), but a vendor record has **only one** value (`Content`). For example, `api.example.com A [ip1, ip2]` is two records at the vendor.

| Field | Description |
|---|---|
| `ID` | Vendor-assigned identifier (empty before creation) |
| `Name`, `Type`, `TTL` | Record name, type, and TTL (seconds). Cloudflare interprets TTL `1` as automatic |
| `Content` | IP for A/AAAA, target domain for CNAME, text for TXT, etc. |
| `Comment` | Vendor record note. Sync uses it as an ownership marker (`managed-by: kube-dynamic-dns`) |

- `Validate()`: `Name` and `Content` are required, `Type` must be supported, `TTL > 0`. A must be IPv4 and AAAA must be IPv6 (same rules as `Record.CheckTarget`)

### Repository ports (`internal/port`)

| Interface | Methods | Notes |
|---|---|---|
| `RecordRepository` | `Create`, `GetByID`, `List`, `Update`, `Delete` | Saving a record also upserts and associates its `Targets`. `Update` replaces all associations |
| `TargetRepository` | `Create`, `GetByID`, `GetByIP`, `List`, `Delete`, `UpdateHealthCheck`, `UpdateHealth` | Upserts by IP. If the IP already exists, keeps the existing row (including its ID and health check settings) and fills the `target` argument with those values. `UpdateHealthCheck` resets the state to `unknown` |
| `HealthChecker` | `Check(ctx, addr, spec)` | Checks a target with one check type. Returns `nil` if healthy |
| `DNSProvider` | `ListRecords`, `GetRecord`, `CreateRecord`, `UpdateRecord`, `DeleteRecord` | Manages DNS vendor records (vendor-neutral). Implementations handle list pagination |

When the target of a single get, update, or delete does not exist, an error wrapping `port.ErrNotFound` is returned. Check for it with `errors.Is(err, port.ErrNotFound)`.
| `AssociationRepository` | `Link`, `Unlink`, `ListTargetsByRecord`, `ListRecordsByTarget`, `ReplaceTargets` | Handles only Record ↔ Target associations |

Deleting a record or target also deletes its association rows in `record_targets` via `ON DELETE CASCADE`.

> Repositories do not call `Validate()`. Validation is done by the use case layer before saving, so always save through the services in `app`.

## Use cases (`internal/app`)

| Service | Methods | Description |
|---|---|---|
| `RecordService` | `Create`, `Get`, `List`, `Update`, `Delete` | Record management. Runs `Validate` before saving; `Update` refreshes `UpdatedAt` |
| `TargetService` | `Create`, `Get`, `GetByIP`, `List`, `Delete`, `SetHealthCheck` | Target management. `GetByIP` canonicalizes the IP before lookup. `SetHealthCheck(nil)` disables checks |
| `AssociationService` | `Link`, `Unlink`, `ReplaceTargets`, `TargetsOf`, `RecordsOf` | Association management. Before linking, verifies that the record and target exist and that `Record.CheckTarget` rules hold. `ReplaceTargets` changes nothing if any target violates the rules |
| `HealthService` | `CheckTarget`, `CheckAll`, `Run` | Runs health checks and stores results. See [Health checks](health-check.md) |
| `DNSRecordService` | `List`, `Get`, `Create`, `Update`, `Delete` | DNS vendor record CRUD. Runs `ProviderRecord.Validate` before each request. `Services.DNSRecords` is `nil` if no vendor is configured |
| `SyncService` | `SyncAll` | Applies internal records and health check results to the DNS vendor. See [DNS sync](dns-sync.md). `nil` if no vendor is configured |
| `HistoryService` | `List`, `Prune` | History queries (newest first, 100 entries by default, 1000 max) and retention-based pruning. See [History](history.md) |
| `Reconciler` | `RunOnce`, `Run` | Periodic job: runs health checks → sync → history pruning in order, once per cycle |
| `AuthService` | `Login`, `Logout`, `AuthenticateSession`, `AuthenticateToken`, `ChangePassword`, `CreateToken`, `ListTokens`, `RevokeToken` | Login, sessions, API tokens, and changing one's own password. See [Authentication and authorization](auth.md) |
| `UserService` | `List`, `Get`, `Create`, `Update`, `Delete`, `EnsureAdmin` | User management (admin). Protects the last active admin and the caller's own account |

Every mutating use case records history **only after the operation succeeds**. The requesting user is passed through the context (`app.WithActor`) and recorded as the history entry's `Actor`. If saving the history entry fails, the operation itself still succeeds and the failure is only logged.

`app.Services` is the struct that bundles these services for injection into adapters (HTTP handlers).
