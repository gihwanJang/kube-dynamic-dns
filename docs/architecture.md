# 아키텍처

kube-dynamic-dns의 기술 스택, 계층 구조, 기동 흐름, 디렉터리 구조입니다.

## 기술 스택

- **Go 1.27**
- **Gin**: HTTP 웹 프레임워크
- **SQLite** (`modernc.org/sqlite`, CGO 불필요): 임베디드 데이터베이스
- **Goose v3**: 스키마 마이그레이션 (SQL 파일을 바이너리에 임베드)
- **caarlos0/env + godotenv + validator**: 환경 변수 기반 설정 로드 및 검증
- **google/uuid**: 엔티티 식별자
- **gRPC** (`google.golang.org/grpc`): gRPC Health Checking Protocol 헬스체크
- **Cloudflare API v4**: DNS 레코드 관리 (SDK 없이 `net/http`로 직접 호출)
- **AWS SDK for Go v2** (`service/route53`): Route 53 레코드 관리, 기본 자격 증명 체인(IRSA 등)
- **Google Cloud DNS API v1 / Azure DNS REST API**: `net/http`로 직접 호출, 인증은 `golang.org/x/oauth2`(Application Default Credentials, Entra ID client credentials)
- **bcrypt** (`golang.org/x/crypto`): 비밀번호 해시
- **React 19 + Vite + TypeScript** (`web/`): 웹 관리 UI. 빌드 결과를 Go 바이너리에 임베드

## 아키텍처

헥사고날(Ports & Adapters) 구조를 따릅니다. 의존성은 항상 바깥(어댑터)에서 안쪽(도메인)으로만 향합니다.

```
                ┌───────────────────────────────────────────┐
                │  cmd/server (main): 시그널 처리만 담당        │
                │  internal/bootstrap (Composition Root):   │
                │  설정 로드, DB 오픈, 의존성 주입,              │
                │  서버 기동·graceful shutdown               │
                └───────────────┬───────────────────────────┘
                                │ 조립
        ┌───────────────────────┼────────────────────────────┐
        ▼                       ▼                            ▼
┌───────────────┐   ┌──────────────────────┐   ┌──────────────────┐ ┌──────────────────────┐
│ adapter/http  │   │         app          │   │  adapter/sqlite  │ │ adapter/healthcheck  │
│ Gin 핸들러     │──▶│ RecordService        │   │  Repository 구현  │ │ HTTP/HTTPS·TCP·gRPC  │
│ (Driving)     │   │ TargetService        │   │  (Driven)        │ │ Checker (Driven)     │
└───────────────┘   │ AssociationService   │   └────────┬─────────┘ └──────────┬───────────┘
                    │ HealthService        │            │ implements           │ implements
                    │ DNSRecordService     │            │                      │
                    │ SyncService          │            │                      │
                    │ HistoryService       │            │                      │
                    │ Reconciler (주기 작업) │            │                      │
                    └──────────┬───────────┘            ▼                      ▼
                               ▼            ┌─────────────────────────────────────────────┐
                               └───────────▶│ port: RecordRepository, TargetRepository,   │
                                            │       AssociationRepository, ErrNotFound,   │
                                            │       HealthChecker, HealthCheckers(등록부), │
                                            │       DNSProvider ◀── adapter/dns/<벤더>     │
                                            │       HistoryRepository                     │
                                            └───────────────────┬─────────────────────────┘
                                           ▼
                       ┌─────────────────────────────────────────┐
                       │  domain: Record, Target,                │
                       │          RecordType, SourceKind         │
                       │  (외부 라이브러리·벤더에 의존하지 않음)       │
                       └─────────────────────────────────────────┘
```

| 계층 | 패키지 | 역할 |
|---|---|---|
| Domain | `internal/domain` | 벤더 중립적인 DNS 레코드·타겟 엔티티와 값 타입 |
| Port | `internal/port` | 도메인이 외부에 요구하는 인터페이스(저장소) 정의 |
| Application | `internal/app` | 유스케이스. 레코드·타겟·연결·헬스체크·동기화·이력·인증·사용자 관리 ([domain.md](domain.md) 참고) |
| Driving Adapter | `internal/adapter/http` | REST API(`/api/v1`), `/healthz`, 웹 UI 정적 파일. 세션·API 토큰 인증, 역할 확인, CSRF 검사, 보안 헤더, 오류→상태 코드 변환, 요청/응답 DTO. `app` 계층에만 의존 |
| Web UI | `web/` | React + Vite SPA. `web/dist`를 `go:embed`로 바이너리에 포함 (`web.Dist()`) |
| Driven Adapter | `internal/adapter/sqlite` | SQLite 연결, 마이그레이션, 저장소 포트 구현체 |
| Driven Adapter | `internal/adapter/healthcheck` | 헬스체크 방식별 `HealthChecker` 구현체와 기본 등록부(`Default()`) |
| Driven Adapter | `internal/adapter/dns/<벤더>` | DNS 벤더별 `DNSProvider` 구현: `cloudflare`, `route53`, `google`, `azure`. RRSet 단위 벤더는 공통 `rrset` 계층 위에서 동작 |
| Config | `internal/config` | `.env` 파일·환경 변수 로드 및 검증 |
| Composition Root | `internal/bootstrap` | 구성 요소 조립, HTTP 서버 기동·종료 (`Run(ctx)`) |
| Entry point | `cmd/server` | SIGINT/SIGTERM을 컨텍스트로 바꿔 `bootstrap.Run` 호출 |

### 기동 흐름 (`bootstrap.Run`)

1. `config.Load()`: `.env.<APP_ENV>` → `.env` 순서로 읽고 환경 변수를 파싱·검증
2. Gin 엔진 생성, Trusted Proxy 설정 (IP/CIDR 형식 오류는 여기서 실패)
3. `sqlite.Open()`: `DATA_DIR` 생성, PRAGMA(WAL, busy_timeout, foreign_keys 등) 적용, 임베드된 goose 마이그레이션 자동 실행
4. 저장소 → 유스케이스(`app.Services`) → `AppHandler` 순으로 주입, 라우트 등록. DNS 벤더(`DNS_PROVIDER`)가 설정되어 있으면 `DNSRecordService`·`SyncService`도 생성 (자격 증명 설정만 읽고, 기동 시 API 호출은 하지 않음)
   - 사용자가 한 명도 없고 `ADMIN_PASSWORD`가 있으면 첫 admin(`ADMIN_USERNAME`)을 만듦
5. `HEALTH_CHECK_INTERVAL > 0`이면 주기 작업 루프(`Reconciler`) 시작: 헬스체크 → DNS 동기화(DNS 벤더 설정 시) → 오래된 이력 정리
6. `:PORT`에서 서버 시작
7. SIGINT/SIGTERM 수신 시 주기 작업 루프를 멈추고, 최대 10초 동안 진행 중인 요청을 마무리한 뒤 종료 (graceful shutdown)

## 프로젝트 구조

```
.
├── api/
│   ├── openapi.yaml                     # REST API 명세 (OpenAPI 3.1), GET /openapi.yaml로 제공
│   └── spec.go                          # 명세 embed
├── cmd/
│   └── server/
│       └── main.go                      # 진입점: 시그널 처리 후 bootstrap.Run 호출
├── internal/
│   ├── domain/                          # 순수 도메인 (외부 의존 없음, uuid 제외)
│   │   ├── doc.go                       # 도메인 모델 개요
│   │   ├── user.go                      # User, Role, Session, APIToken, 비밀번호 규칙
│   │   ├── health.go                    # HealthCheck(명세), Health(상태), Kind·Status 상수
│   │   ├── errors.go                    # ErrInvalid (도메인 규칙 위반)
│   │   ├── provider_record.go           # ProviderRecord (벤더 레코드 한 건)
│   │   ├── event.go                     # Event (이력 한 건), EventKind
│   │   ├── record.go                    # Record 엔티티, Validate, CheckTarget, ServingTargets
│   │   ├── record_type.go               # RecordType 상수, IsValid, UsesTargets
│   │   ├── target.go                    # Target 엔티티, NewTarget, Validate, IsServing
│   │   └── source_kind.go               # SourceKind 상수, IsValid
│   ├── port/                            # 저장소 인터페이스
│   │   ├── errors.go                    # ErrNotFound, ErrConflict
│   │   ├── user_repository.go           # UserRepository, SessionRepository, APITokenRepository
│   │   ├── health_checker.go            # HealthChecker, HealthCheckers(등록부)
│   │   ├── dns_provider.go              # DNSProvider, DNSRecordFilter
│   │   ├── history_repository.go        # HistoryRepository, HistoryFilter
│   │   ├── record_repository.go
│   │   ├── target_repository.go
│   │   └── association_repository.go
│   ├── app/
│   │   ├── services.go                  # 유스케이스 묶음 (어댑터 주입용)
│   │   ├── record_service.go            # RecordService
│   │   ├── target_service.go            # TargetService
│   │   ├── association_service.go       # AssociationService
│   │   ├── health_service.go            # HealthService (검사·주기 실행)
│   │   ├── dns_record_service.go        # DNSRecordService (벤더 레코드 CRUD)
│   │   ├── sync_service.go              # SyncService (헬스체크 결과 → 벤더 동기화)
│   │   ├── history_service.go           # HistoryService (이력 조회·정리), 이력 기록 헬퍼
│   │   ├── reconciler.go                # Reconciler (헬스체크 → 동기화 → 이력 정리 주기 작업)
│   │   ├── actor.go                     # WithActor/ActorFrom (요청 사용자 → 이력 작업자)
│   │   ├── auth_service.go              # AuthService (로그인·세션·API 토큰·비밀번호, 로그인 잠금)
│   │   └── user_service.go              # UserService (사용자 관리, 첫 admin)
│   ├── bootstrap/
│   │   └── bootstrap.go                 # Composition Root, Run(ctx), graceful shutdown
│   ├── adapter/
│   │   ├── dns/                         # DNS 벤더 어댑터 (port.DNSProvider 구현)
│   │   │   ├── doc.go
│   │   │   ├── cloudflare/
│   │   │   │   └── client.go            # Cloudflare API v4
│   │   │   ├── rrset/
│   │   │   │   ├── provider.go          # RRSet 벤더 공통 DNSProvider (값별 ID, 레지스트리 TXT Comment)
│   │   │   │   └── rdata.go             # 존 파일 rdata 변환 (TXT 따옴표, 끝의 점)
│   │   │   ├── route53/
│   │   │   │   └── client.go            # AWS Route 53 (AWS SDK v2)
│   │   │   ├── google/
│   │   │   │   └── client.go            # Google Cloud DNS API v1
│   │   │   └── azure/
│   │   │       └── client.go            # Azure DNS (ARM REST)
│   │   ├── healthcheck/
│   │   │   ├── doc.go                   # 패키지 개요, Default() 등록부
│   │   │   ├── http.go                  # HTTPChecker (http/https)
│   │   │   ├── tcp.go                   # TCPChecker
│   │   │   └── grpc.go                  # GRPCChecker (grpc.health.v1)
│   │   ├── http/
│   │   │   ├── app_handler.go           # 라우트 등록 (역할별 그룹), 본문 크기 제한
│   │   │   ├── auth.go                  # 인증 미들웨어·CSRF·역할 확인, /auth/*, /users
│   │   │   ├── web.go                   # 웹 UI 정적 파일·SPA 폴백, 보안 헤더
│   │   │   ├── errors.go                # 오류 → HTTP 상태 변환, 공통 응답
│   │   │   ├── dto.go                   # 요청·응답 DTO
│   │   │   ├── records.go               # /records, 연결 API
│   │   │   ├── targets.go               # /targets, 헬스체크 API
│   │   │   ├── history.go               # /history
│   │   │   └── dns.go                   # /dns/records, /dns/sync
│   │   └── sqlite/
│   │       ├── sqlite.go                # 연결, PRAGMA, goose 마이그레이션(Provider API)
│   │       ├── query.go                 # 트랜잭션·조회·스캔 공용 헬퍼
│   │       ├── history_repository.go    # HistoryRepository 구현
│   │       ├── record_repository.go     # RecordRepository 구현
│   │       ├── target_repository.go     # TargetRepository 구현
│   │       ├── association_repository.go# AssociationRepository 구현
│   │       ├── user_repository.go       # User·Session·APIToken 저장소 구현
│   │       └── migrations/
│   │           ├── 000001_create_records_table.sql
│   │           ├── 000002_add_target_health.sql
│   │           ├── 000003_create_events_table.sql
│   │           └── 000004_create_auth_tables.sql
│   └── config/
│       └── config.go                    # 환경 변수 로드·검증
├── web/                                 # 웹 UI (React + Vite + TypeScript)
│   ├── embed.go                         # dist를 바이너리에 포함 (web.Dist())
│   ├── src/                             # api.ts(클라이언트·CSRF), auth.tsx(로그인 상태), pages/(화면별)
│   ├── test/                            # 웹 UI 테스트 (unit: Vitest, e2e: Playwright)
│   └── dist/                            # 빌드 결과 (git 제외, .gitkeep만 유지)
├── test/                                # 테스트 (development.md의 "테스트" 참고)
├── scripts/
│   ├── build.sh                         # 웹 UI + 서버 빌드
│   └── coverage.sh                      # 커버리지 집계
├── deploy/                              # Kubernetes 매니페스트와 배포 안내
├── docs/                                # 설계·기능 문서
├── data/                                # SQLite 파일 (git 제외)
├── .env.dev                             # 개발 환경 변수
├── go.mod
└── go.sum
```
