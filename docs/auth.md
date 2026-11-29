# Authentication and authorization

Users and roles, and authentication with sessions and API tokens.

## Authentication and authorization

### Users and roles

Users are stored in the SQLite `users` table with bcrypt hashes. There are three roles, and each higher role has all the permissions of the roles below it.

| Role | Permissions |
|---|---|
| `viewer` | Read (records, targets, history, DNS vendor records) |
| `editor` | viewer + change records, targets, links, health checks, and DNS vendor records; run immediate health checks; sync |
| `admin` | editor + manage users |

Every role can use its own profile, password, and API tokens (`/auth/*`). Roles are checked in the HTTP adapter's route groups (`requireRole`), and the OpenAPI specification lists the role for each operation in `x-required-role`.

- **Protection rules:** Changing your own role, disabling yourself, or deleting yourself is rejected. Any change that would leave no active admin is also rejected (400).
- **Immediate effect:** Disabling a user or resetting their password terminates all of that user's sessions and rejects their API tokens.
- **First admin:** If the server starts with `ADMIN_PASSWORD` set and no users exist, it creates an admin named `ADMIN_USERNAME` (default `admin`). The value is ignored once users exist, so after the first login you can change the password and remove it. If there are no users and no `ADMIN_PASSWORD`, a warning is logged.

### Authentication methods

| Method | Use | Transport | Notes |
|---|---|---|---|
| Session cookie | Web UI | `kdd_session` cookie (HttpOnly, SameSite=Strict, Secure when `COOKIE_SECURE`) | Lifetime is `SESSION_TTL` (default 12h). Non-GET requests require the `X-CSRF-Token` header |
| API token | Automation (CI, scripts) | `Authorization: Bearer kdd_…` | Issued by a user and acts with that user's role. Expiration can be set |

- **Token storage:** Session tokens and API tokens are stored only as SHA-256 hashes, never in plain text. The API token secret is shown only once, in the issuance response.
- **CSRF protection:** The login response and `GET /auth/me` return `csrf_token`. Cookie-authenticated requests that change state must send this value in the `X-CSRF-Token` header; if it is missing or different, the request fails with 403. Login requests also accept only `Content-Type: application/json` (preventing form submissions from other sites).
- **Brute-force protection:** After 5 failed attempts for the same username within 15 minutes, login is blocked for 15 minutes (429).
  - Failures are tracked in process memory, so a restart resets them.
  - A hash comparison is also performed for nonexistent users so they take the same time, and the response alone does not reveal whether an account exists.
- **Password change:** Changing your own password terminates all of your other sessions except the current one.
- **Security headers:** Every response includes `Content-Security-Policy` (same-origin scripts only), `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, and `Referrer-Policy`.

> In production, run behind HTTPS (an Ingress or similar) and set `COOKIE_SECURE=true`. With `APP_ENV=prod`, the server does not start unless `COOKIE_SECURE` is `true`.
