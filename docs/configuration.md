# 설정

환경 변수와 `.env` 파일로 하는 설정입니다.

## 설정

환경 변수 또는 `.env.<APP_ENV>` 파일로 설정합니다. 이미 설정된 변수는 덮어쓰지 않으므로 우선순위는 다음과 같습니다.

1. 셸 환경 변수 (최우선)
2. `.env.<APP_ENV>` (예: `.env.dev`)
3. `.env`
4. 코드의 `envDefault` 값

| 환경 변수 | 설명 | 기본값 | 검증 |
|---|---|---|---|
| `APP_ENV` | 실행 환경 | `dev` | `dev`, `test`, `staging`, `prod` |
| `PORT` | 서버 포트 | `8080` (`.env.dev`는 `58080`) | 1–65535 |
| `GIN_MODE` | Gin 모드 | `debug` | `debug`, `release`, `test` |
| `TRUSTED_PROXIES` | 신뢰할 프록시 IP/CIDR (쉼표 구분) | 없음 (`.env.dev`는 `127.0.0.1`) | IP 또는 CIDR (서버 기동 시 Gin이 검증) |
| `DATA_DIR` | SQLite 파일 저장 디렉터리 | `./data` | |
| `HEALTH_CHECK_INTERVAL` | 주기 작업(헬스체크 → DNS 동기화 → 이력 정리) 주기 (Go duration, 예: `15s`, `1m`). `0`이면 모두 끔 | `30s` | 0 이상 |
| `DNS_PROVIDER` | DNS 벤더 | 없음 (`CLOUDFLARE_API_TOKEN`이 있으면 `cloudflare`, 없으면 DNS 벤더 미사용) | `cloudflare`, `route53`, `google`, `azure` |
| `CLOUDFLARE_API_TOKEN` | Cloudflare API Token (Zone DNS Edit 권한) | 없음 | `CLOUDFLARE_ZONE_ID`와 함께 지정. `cloudflare`면 필수 |
| `CLOUDFLARE_ZONE_ID` | 관리할 Zone ID | 없음 | `CLOUDFLARE_API_TOKEN`과 함께 지정 |
| `CLOUDFLARE_API_BASE_URL` | API 주소 (테스트·프록시용) | `https://api.cloudflare.com/client/v4` | |
| `CLOUDFLARE_PROXIED` | A/AAAA/CNAME을 프록시 레코드로 생성 | `false` | `true`/`false` |
| `ROUTE53_HOSTED_ZONE_ID` | Route 53 Hosted Zone ID | 없음 | `route53`이면 필수 |
| `ROUTE53_API_BASE_URL` | Route 53 API 주소 (테스트·프록시용) | SDK 기본값 | |
| `AWS_ACCESS_KEY_ID` 등 | AWS 자격 증명 (AWS SDK 표준 변수. IRSA면 `AWS_ROLE_ARN`·`AWS_WEB_IDENTITY_TOKEN_FILE`이 자동 주입) | SDK 기본 체인 | |
| `GOOGLE_DNS_MANAGED_ZONE` | Cloud DNS Managed Zone 이름 (예: `example-com`) | 없음 | `google`이면 필수 |
| `GOOGLE_CLOUD_PROJECT` | Managed Zone이 있는 프로젝트 | 자격 증명의 프로젝트 | 둘 다 없으면 기동 실패 |
| `GOOGLE_APPLICATION_CREDENTIALS` | 서비스 계정 키 파일 (Workload Identity면 비움) | ADC 기본 체인 | |
| `GOOGLE_DNS_API_BASE_URL` | Cloud DNS API 주소 (테스트·프록시용) | `https://dns.googleapis.com/dns/v1` | |
| `AZURE_TENANT_ID`, `AZURE_CLIENT_ID` | Entra ID 테넌트·서비스 주체(앱) ID | 없음 | `azure`면 필수 |
| `AZURE_CLIENT_SECRET` | 클라이언트 비밀 | 없음 | `azure`면 이것 또는 `AZURE_FEDERATED_TOKEN_FILE` 필수 |
| `AZURE_FEDERATED_TOKEN_FILE` | Workload Identity 토큰 파일 (AKS 웹훅이 주입) | 없음 | |
| `AZURE_SUBSCRIPTION_ID`, `AZURE_RESOURCE_GROUP`, `AZURE_DNS_ZONE` | DNS Zone 위치와 이름(도메인) | 없음 | `azure`면 필수 |
| `AZURE_AUTHORITY_HOST` | Entra ID 주소 (소버린 클라우드·테스트용) | `https://login.microsoftonline.com` | |
| `AZURE_RESOURCE_MANAGER_URL` | ARM 주소 (소버린 클라우드·테스트용) | `https://management.azure.com` | |
| `SYNC_DRY_RUN` | DNS 동기화 변경을 적용하지 않고 로그로만 남김 | `false` | `true`/`false` |
| `HISTORY_RETENTION` | 이력 보관 기간. `0`이면 영구 보관 | `720h` (30일) | 0 이상 |
| `ADMIN_USERNAME` | 사용자가 없을 때 만들 첫 admin 이름 | `admin` | |
| `ADMIN_PASSWORD` | 첫 admin 비밀번호. 사용자가 이미 있으면 무시 | 없음 (`.env.dev`는 개발용 값) | 8자 이상 (아니면 기동 실패) |
| `SESSION_TTL` | 웹 로그인 세션 유효 기간 | `12h` | 0보다 큼 |
| `COOKIE_SECURE` | 세션 쿠키를 HTTPS에서만 전송 | `false` | `APP_ENV=prod`면 `true` 필수 |
| `METRICS_ENABLED` | `GET /metrics`(Prometheus, 인증 없음)를 엶 | `true` | `true`/`false` |

> DNS 벤더 자격 증명(Cloudflare API Token, AWS Secret Access Key, Azure Client Secret, 서비스 계정 키)과 `ADMIN_PASSWORD`는 비밀 값입니다. 운영용 `.env.*` 파일에 넣는다면 그 파일을 저장소에 커밋하지 마세요. 배포 환경에서는 Kubernetes Secret 등으로 주입하세요.
