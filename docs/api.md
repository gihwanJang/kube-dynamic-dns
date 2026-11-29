# REST API

Authentication, endpoints, and request/response formats for the `/api/v1` REST API.

## REST API

All APIs live under `/api/v1` and exchange JSON. Only `GET /healthz` (server health), `GET /openapi.yaml` (API specification), `GET /metrics` (Prometheus metrics), and `POST /api/v1/auth/login`, and `GET /api/v1/config` (public UI settings such as the default language) are open without authentication. For authentication methods and roles, see [Authentication and authorization](auth.md).

### OpenAPI specification

The full request and response schemas are in [`api/openapi.yaml`](../api/openapi.yaml) (OpenAPI 3.1). You can also fetch it from a running server.

```bash
curl http://localhost:58080/openapi.yaml -o openapi.yaml
# View in Swagger UI
docker run --rm -p 8081:8080 -e SWAGGER_JSON=/spec/openapi.yaml -v "$PWD/api:/spec" swaggerapi/swagger-ui
```

Tests keep the specification in sync with the actual API (`test/adapter/http/openapi_test.go`).

- The test fails if a path or method exists only in the registered routes or only in the specification.
- **Every response** in the REST API tests is validated against the specification. The test fails on an undocumented status code, a missing required field, an undocumented field, or a mismatched type, enum, uuid, or date-time format.

If you change the API, update `api/openapi.yaml` as well, or the tests will fail.

### Authentication

For automation, use an API token. Issue one from **My account** in the web UI, or call the API with a login session.

```bash
B=http://localhost:58080/api/v1
# Log in (save the cookie) → issue a token using csrf_token
CSRF=$(curl -s -c jar -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"..."}' $B/auth/login | jq -r .csrf_token)
curl -s -b jar -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
  -d '{"name":"ci","expires_in":"2160h"}' $B/auth/tokens | jq -r .secret
# → kdd_… (shown only this once)

export TOKEN=kdd_...
curl -H "Authorization: Bearer $TOKEN" $B/records
```

### Endpoints

The minimum required role is noted in parentheses. Reads (GET) require viewer; changes require editor.

**Authentication and own account**

| Method | Path | Description | Success |
|---|---|---|---|
| POST | `/auth/login` | Log in (no authentication). Sets the session cookie and returns `csrf_token` | 200 |
| POST | `/auth/logout` | Log out (deletes the session, expires the cookie) | 204 |
| GET | `/auth/me` | Current user, authentication method, and `csrf_token` (for sessions) | 200 |
| PUT | `/auth/password` | Change your own password `{"current_password","new_password"}`. Other sessions are terminated | 204 |
| PUT | `/auth/locale` | Set your own UI language `{"locale"}` (`en`, `ko`, or `""` to clear) | 200 |
| GET | `/auth/tokens` | List your API tokens (secrets not included) | 200 |
| POST | `/auth/tokens` | Issue `{"name","expires_in"}` → `{"token", "secret"}` | 201 |
| DELETE | `/auth/tokens/{id}` | Revoke your token (another user's token returns 404) | 204 |

**Users (admin)**

| Method | Path | Description | Success |
|---|---|---|---|
| GET | `/users` | List (by name) | 200 |
| POST | `/users` | Create `{"username","password","role"}`. 409 if the name is taken | 201 |
| GET | `/users/{id}` | Get | 200 |
| PATCH | `/users/{id}` | Update only the fields sent `{"role","disabled","password"}` | 200 |
| DELETE | `/users/{id}` | Delete (also deletes sessions and tokens) | 204 |

**Records**

| Method | Path | Description | Success |
|---|---|---|---|
| GET | `/records` | List | 200 |
| POST | `/records` | Create. If `targets` is included, targets are created or reused by IP and linked | 201 |
| GET | `/records/{id}` | Get (includes linked targets and health) | 200 |
| PUT | `/records/{id}` | Update name, type, value, and TTL. **Target links are kept** (manage them with the link APIs below) | 200 |
| DELETE | `/records/{id}` | Delete | 204 |
| GET | `/records/{id}/targets` | List linked targets | 200 |
| PUT | `/records/{id}/targets` | Replace all links `{"target_ids": [...]}`. If any link violates a rule, nothing changes | 200 |
| PUT | `/records/{id}/targets/{target_id}` | Link (idempotent) | 204 |
| DELETE | `/records/{id}/targets/{target_id}` | Unlink (idempotent) | 204 |

**Targets and health checks**

| Method | Path | Description | Success |
|---|---|---|---|
| GET | `/targets` | List. Use `?ip=` to find a single IP (empty list if not found) | 200 |
| POST | `/targets` | Create. **If the IP already exists, returns the existing target with 200**; returns 201 when newly created | 201 / 200 |
| GET | `/targets/{id}` | Get | 200 |
| DELETE | `/targets/{id}` | Delete (links are deleted too) | 204 |
| GET | `/targets/{id}/records` | List records that use this target | 200 |
| PUT | `/targets/{id}/health-check` | Set the health check spec (status resets to `unknown`) | 200 |
| DELETE | `/targets/{id}/health-check` | Remove the health check | 204 |
| POST | `/targets/{id}/health-check/run` | Run a check immediately and return the result. 409 if no spec is set. DNS is updated on the next cycle | 200 |

**History**

| Method | Path | Description |
|---|---|---|
| GET | `/history` | Newest first. `?kind=`, `?subject_id=`, `?actor=`, `?since=`/`?until=` (RFC3339), `?limit=` (default 100, max 1000) |

**DNS vendor (when `DNS_PROVIDER` is set; 503 if not set)**

| Method | Path | Description | Success |
|---|---|---|---|
| GET | `/dns/records` | List vendor records. `?name=`, `?type=` | 200 |
| POST | `/dns/records` | Create a vendor record (`name`, `type`, `content`, `ttl` (default 300), `comment`) | 201 |
| GET | `/dns/records/{id}` | Get | 200 |
| PUT | `/dns/records/{id}` | Overwrite entirely | 200 |
| DELETE | `/dns/records/{id}` | Delete | 204 |
| GET | `/dns/status` | Sync run status (last run and last success time, last error, cumulative counts). See [DNS sync](dns-sync.md#sync-status) | 200 |
| POST | `/dns/sync` | Sync immediately. With `?dry_run=true`, returns only the plan. If some changes fail, returns 502 + `result` (with `error` per change) | 200 |

> Records created directly through `/dns/records` carry no managed marker, so sync does not delete them. Manage records that should be synced through `/records` and `/targets`.
> Manual syncs and the periodic job are serialized so they never run concurrently.

### Request and response format

- List responses are `{"items": [...]}` (`[]` when empty).
- Error responses are `{"error": "message", "code": "not_found"}`. `error` is an English detail message; `code` is a stable identifier (`invalid_argument`, `unauthenticated`, `forbidden`, `not_found`, `conflict`, `no_health_check`, `too_many_attempts`, `unsupported_media_type`, `provider_not_configured`, `upstream`, `internal`) that clients use to show a localized message.
- `timeout` in a health check spec is a Go duration string (for example, `"500ms"`, `"5s"`).
- `serving` in a target response indicates whether the target is included in DNS (`true` unless `unhealthy`).
- Request bodies are limited to 1MB.

| Status | When |
|---|---|
| 400 | Malformed JSON, path ID, or query; domain rule violation (for example, IPv6 in an A record, invalid health check spec) |
| 401 | Not authenticated (no session or token, expired or revoked, disabled user), login failure |
| 403 | Insufficient role, missing or mismatched `X-CSRF-Token` on a session-authenticated request |
| 404 | Not found (record, target, vendor record, user, token) |
| 409 | Checking a target with no health check spec, duplicate username |
| 415 | Login request that is not JSON |
| 429 | Too many failed logins |
| 500 | Internal error (details are logged only, not exposed in the response) |
| 502 | DNS vendor error (vendor error code and message are passed through) |
| 503 | DNS vendor not configured |

### Examples

```bash
B=http://localhost:58080/api/v1; H="Authorization: Bearer $TOKEN"

# Create a record + target (with a health check)
curl -H "$H" -X POST $B/records -d '{
  "name": "api.example.com", "type": "A", "ttl": 60,
  "targets": [
    {"ip": "203.0.113.10", "source_kind": "k8s_node", "source_id": "node-a",
     "health_check": {"kind": "http", "port": 15021, "path": "/healthz/ready", "timeout": "2s"}}
  ]
}'

# Check a target immediately
curl -H "$H" -X POST $B/targets/<target-id>/health-check/run
# → {"status":"healthy","checked_at":"..."}

# Review the sync plan, then apply it
curl -H "$H" -X POST "$B/dns/sync?dry_run=true"
curl -H "$H" -X POST $B/dns/sync

# Health status change history for a specific target
curl -H "$H" "$B/history?kind=target.health_changed&subject_id=<target-id>"
```
