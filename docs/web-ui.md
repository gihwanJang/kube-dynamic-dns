# Web UI

The React admin UI embedded in the binary.

## Web UI

Building the React SPA in `web/` embeds `web/dist` into the Go binary, so the UI opens directly at the server address (`/`). Paths other than `/api/` are served as static files or `index.html` (client-side routing).

| Page | Contents |
|---|---|
| Login | Username and password; language picker |
| Records | List (target IPs, health status), create; on the detail page, edit, delete, link/unlink targets, add new IPs |
| Targets | List (health status, failure reason, last check), create; on the detail page, configure the health check (inputs per method), run a check immediately, remove it; linked records |
| DNS provider | List DNS provider records (synced vs. manual), create, edit, delete; preview and apply sync |
| History | Filter by kind, actor, subject, and count |
| Users (admin) | Create, change role, disable, reset password, delete |
| My account | Change password; issue (secret shown once) and revoke API tokens |

Buttons that your role cannot use are hidden; the server performs the actual permission checks.

### Languages

The UI is available in English and Korean. The language is chosen in this order:

1. The signed-in user's saved preference (set with the language picker in the sidebar; stored in the account via `PUT /api/v1/auth/locale`)
2. The language picked on this browser before logging in (stored in `localStorage`)
3. The server default, `DEFAULT_LOCALE` (served by `GET /api/v1/config`)
4. The browser languages (`navigator.languages`)
5. English

API errors carry a machine-readable `code`, which the UI shows as a localized message followed by the server's English detail.

To add a language, add its code to `domain.Locales` (Go), to `DEFAULT_LOCALE` validation and the `Locale` schema in `api/openapi.yaml`, and to `web/src/i18n/locale.ts`, then add a table for it in every file under `web/src/i18n/messages/` (the TypeScript compiler reports missing keys).

```bash
# Build (output: web/dist → included in the next go build)
cd web && npm ci && npm run build

# Development: with the Go server (58080) running, start the Vite dev server (API is proxied)
go run ./cmd/server          # in another terminal
cd web && npm run dev        # http://localhost:5173
```

If the UI is not built, `web/dist` contains only `.gitkeep`, and `/` responds with the `web UI is not built` notice. The API works as usual. `scripts/build.sh` builds the web UI and the server in one step.
