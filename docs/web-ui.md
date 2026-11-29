# Web UI

The React admin UI embedded in the binary.

## Web UI

Building the React SPA in `web/` embeds `web/dist` into the Go binary, so the UI opens directly at the server address (`/`). Paths other than `/api/` are served as static files or `index.html` (client-side routing).

| Page | Contents |
|---|---|
| 로그인 (Login) | Username and password |
| 레코드 (Records) | List (target IPs, health status), create; on the detail page, edit, delete, link/unlink targets, add new IPs |
| 타겟 (Targets) | List (health status, failure reason, last check), create; on the detail page, configure the health check (inputs per method), run a check immediately, remove it; linked records |
| DNS 벤더 (DNS providers) | List DNS provider records (synced vs. manual), create, edit, delete; preview and apply sync |
| 이력 (History) | Filter by kind, actor, subject, and count |
| 사용자 (Users) (admin) | Create, change role, disable, reset password, delete |
| 내 계정 (My account) | Change password; issue (secret shown once) and revoke API tokens |

Buttons that your role cannot use are hidden; the server performs the actual permission checks.

```bash
# Build (output: web/dist → included in the next go build)
cd web && npm ci && npm run build

# Development: with the Go server (58080) running, start the Vite dev server (API is proxied)
go run ./cmd/server          # in another terminal
cd web && npm run dev        # http://localhost:5173
```

If the UI is not built, `web/dist` contains only `.gitkeep`, and `/` responds with the `web UI is not built` notice. The API works as usual. `scripts/build.sh` builds the web UI and the server in one step.
