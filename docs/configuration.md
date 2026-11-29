# Configuration

Configuration through environment variables and `.env` files.

## Configuration

Configure the service with environment variables or a `.env.<APP_ENV>` file. Variables that are already set are never overwritten, so the precedence is:

1. Shell environment variables (highest)
2. `.env.<APP_ENV>` (for example, `.env.dev`)
3. `.env`
4. `envDefault` values in code

| Environment variable | Description | Default | Validation |
|---|---|---|---|
| `APP_ENV` | Runtime environment | `dev` | `dev`, `test`, `staging`, `prod` |
| `PORT` | Server port | `8080` (`58080` in `.env.dev`) | 1–65535 |
| `GIN_MODE` | Gin mode | `debug` | `debug`, `release`, `test` |
| `TRUSTED_PROXIES` | Trusted proxy IPs/CIDRs (comma-separated) | None (`127.0.0.1` in `.env.dev`) | IP or CIDR (validated by Gin at server startup) |
| `DATA_DIR` | Directory for the SQLite file | `./data` | |
| `HEALTH_CHECK_INTERVAL` | Interval of the periodic job (health check → DNS sync → history cleanup) as a Go duration (for example, `15s`, `1m`). `0` disables all of it | `30s` | 0 or greater |
| `DNS_PROVIDER` | DNS vendor | None (`cloudflare` if `CLOUDFLARE_API_TOKEN` is set; otherwise no DNS vendor is used) | `cloudflare`, `route53`, `google`, `azure` |
| `CLOUDFLARE_API_TOKEN` | Cloudflare API Token (Zone DNS Edit permission) | None | Set together with `CLOUDFLARE_ZONE_ID`. Required for `cloudflare` |
| `CLOUDFLARE_ZONE_ID` | Zone ID to manage | None | Set together with `CLOUDFLARE_API_TOKEN` |
| `CLOUDFLARE_API_BASE_URL` | API address (for testing and proxies) | `https://api.cloudflare.com/client/v4` | |
| `CLOUDFLARE_PROXIED` | Create A/AAAA/CNAME records as proxied records | `false` | `true`/`false` |
| `ROUTE53_HOSTED_ZONE_ID` | Route 53 Hosted Zone ID | None | Required for `route53` |
| `ROUTE53_API_BASE_URL` | Route 53 API address (for testing and proxies) | SDK default | |
| `AWS_ACCESS_KEY_ID`, etc. | AWS credentials (standard AWS SDK variables. With IRSA, `AWS_ROLE_ARN` and `AWS_WEB_IDENTITY_TOKEN_FILE` are injected automatically) | SDK default chain | |
| `GOOGLE_DNS_MANAGED_ZONE` | Cloud DNS Managed Zone name (for example, `example-com`) | None | Required for `google` |
| `GOOGLE_CLOUD_PROJECT` | Project that contains the Managed Zone | Project from the credentials | Startup fails if neither is available |
| `GOOGLE_APPLICATION_CREDENTIALS` | Service account key file (leave empty for Workload Identity) | ADC default chain | |
| `GOOGLE_DNS_API_BASE_URL` | Cloud DNS API address (for testing and proxies) | `https://dns.googleapis.com/dns/v1` | |
| `AZURE_TENANT_ID`, `AZURE_CLIENT_ID` | Entra ID tenant and service principal (app) IDs | None | Required for `azure` |
| `AZURE_CLIENT_SECRET` | Client secret | None | For `azure`, this or `AZURE_FEDERATED_TOKEN_FILE` is required |
| `AZURE_FEDERATED_TOKEN_FILE` | Workload Identity token file (injected by the AKS webhook) | None | |
| `AZURE_SUBSCRIPTION_ID`, `AZURE_RESOURCE_GROUP`, `AZURE_DNS_ZONE` | DNS zone location and name (domain) | None | Required for `azure` |
| `AZURE_AUTHORITY_HOST` | Entra ID address (for sovereign clouds and testing) | `https://login.microsoftonline.com` | |
| `AZURE_RESOURCE_MANAGER_URL` | ARM address (for sovereign clouds and testing) | `https://management.azure.com` | |
| `SYNC_DRY_RUN` | Log DNS sync changes without applying them | `false` | `true`/`false` |
| `HISTORY_RETENTION` | History retention period. `0` keeps history forever | `720h` (30 days) | 0 or greater |
| `ADMIN_USERNAME` | Name of the first admin created when no users exist | `admin` | |
| `ADMIN_PASSWORD` | First admin password. Ignored if users already exist | None (development value in `.env.dev`) | At least 8 characters (otherwise startup fails) |
| `SESSION_TTL` | Web login session lifetime | `12h` | Greater than 0 |
| `COOKIE_SECURE` | Send the session cookie over HTTPS only | `false` | Must be `true` when `APP_ENV=prod` |
| `DEFAULT_LOCALE` | Web UI language for users without a saved preference. Empty follows the browser language | empty | `en`, `ko` |
| `METRICS_ENABLED` | Expose `GET /metrics` (Prometheus, no authentication) | `true` | `true`/`false` |

> DNS vendor credentials (Cloudflare API Token, AWS Secret Access Key, Azure Client Secret, service account key) and `ADMIN_PASSWORD` are secrets. If you put them in a production `.env.*` file, do not commit that file to the repository. In deployed environments, inject them with a Kubernetes Secret or similar.
