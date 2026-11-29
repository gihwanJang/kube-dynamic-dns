# DNS sync

The rules for applying health check results to DNS provider records, and how to check sync status.

## DNS sync

`SyncService` reconciles the **list of healthy IPs** (`Record.ServingTargets()`) of each internal A/AAAA record with the DNS provider's records. When a health check marks an IP unhealthy, the sync in the same cycle removes it from the provider; when it recovers, it is added back.

```
HealthService ──(health_status)──▶ SQLite ──Record.ServingTargets()──┐
                                                                    ▼
DNS provider ──ListRecords(all)──▶ SyncService.plan ──▶ create → update → delete ──▶ DNS provider
```

### Safety rules

| Situation | Action |
|---|---|
| A desired IP is missing at the provider | **Create** it with the managed marker (`comment: managed-by: kube-dynamic-dns`) |
| A **manual** record with the same value as a desired IP exists | **Adopt** it instead of creating a new one: add the managed marker and align the TTL (an existing comment is kept as `comment \| marker`) |
| A managed record is not among the desired IPs (unhealthy, detached, duplicate) | **Delete** |
| A **manual** record is not among the desired IPs | **Leave it alone**. Reported in `SyncResult.Unmanaged` and a warning log |
| **All** IPs of a record are unhealthy | Keep **all IPs** instead of removing them all (fail-open). Warning log |
| A record with no attached targets | Delete managed records for that name (manual records are kept) |
| A record is deleted locally | Delete managed records for that name |
| A managed record has a different TTL | Update. Provider automatic TTL (`1`, for proxied records etc.) is left as is |
| Non-A/AAAA records | Not synced |

- **Deletion only happens to records with the managed marker.** Connecting to an existing zone for the first time never deletes records created by people.
- Names are compared case-insensitively, ignoring a trailing `.`, and IPs are compared after normalization.
- If several local records share a name and type, their IPs are merged and the shortest TTL is used.
- Changes are applied in the order create → update → delete to minimize moments when a record is empty during replacement. If one change fails, the rest are still applied, and failures are reported in the result and logs.
- With `SYNC_DRY_RUN=true`, changes are computed and only logged (no history is recorded either). Run a dry run first to review the plan when connecting to a real zone for the first time.
- Applied changes are recorded in history whether they succeed or fail (`dns.created/updated/deleted`, with `error` on failure).

### Sync status

Sync failures (for example, an expired provider token or an IP restriction on the token) keep DNS from being updated, but are easy to miss in logs alone. So sync status is available in three places.

| Where | What |
|---|---|
| Web UI | The "동기화 상태" (Sync status) card on the **DNS 벤더** (DNS providers) page: state, last run and success time, last error, last result. While sync is failing, a warning (`!`) appears on the DNS 벤더 menu item in the sidebar on every page |
| REST API | `GET /api/v1/dns/status` (viewer or higher) |
| Prometheus | `GET /metrics` (no authentication; disable with `METRICS_ENABLED=false`) |

```jsonc
// GET /api/v1/dns/status
{
  "dry_run": false,
  "runs": 120, "failures": 3, "consecutive_failures": 3,   // consecutive_failures > 0 means sync is failing
  "last_run_at": "2026-11-27T13:48:43Z",
  "last_success_at": "2026-11-27T13:47:13Z",
  "last_error": "cloudflare GET dns_records: status 401: 10000: Authentication error",
  "last_result": { "changes": 0, "failed_changes": 0, "unmanaged": 0, "fail_open": [] }
}
```

- Counts periodic syncs and `POST /dns/sync` (excluding dry runs). `?dry_run=true`, which only computes a plan, is not counted.
- Status is kept only in process memory and is **reset on restart**. Past changes remain in history (`dns.*`).

| Metric | Type | Description |
|---|---|---|
| `kdd_uptime_seconds` | gauge | Time since the server started |
| `kdd_targets{status}` | gauge | Number of targets by health status (`healthy`/`unhealthy`/`unknown`) |
| `kdd_target_serving{ip}` | gauge | 1 if the target is included in DNS, 0 if removed because it is unhealthy |
| `kdd_dns_sync_enabled` | gauge | Whether a DNS provider is configured. If 0, the metrics below are not exported |
| `kdd_dns_sync_dry_run` | gauge | Whether `SYNC_DRY_RUN` is set |
| `kdd_dns_sync_runs_total` / `kdd_dns_sync_failures_total` | counter | Number of sync runs and failures |
| `kdd_dns_sync_consecutive_failures` | gauge | Consecutive failures since the last success |
| `kdd_dns_sync_last_run_timestamp_seconds` / `kdd_dns_sync_last_success_timestamp_seconds` | gauge | Time of the last run and last success (Unix seconds, 0 if none) |
| `kdd_dns_sync_changes_total{action,result}` | counter | Number of provider record changes (`create`/`update`/`delete` × `applied`/`failed`) |
| `kdd_dns_sync_unmanaged_records` / `kdd_dns_sync_fail_open_records` | gauge | In the last sync, the number of manual records left alone / records kept by fail-open |

Example alert rules: `kdd_dns_sync_consecutive_failures > 2` (sync keeps failing), `time() - kdd_dns_sync_last_success_timestamp_seconds > 300` (no success for more than 5 minutes), `kdd_target_serving == 0` (IP removed from DNS).

> `/metrics` exposes target IPs without authentication. If the service is exposed outside the cluster, block this path or disable it with `METRICS_ENABLED=false`.
