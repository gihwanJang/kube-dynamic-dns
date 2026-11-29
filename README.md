# kube-dynamic-dns

Kubernetes 환경의 Istio Gateway(노드·로드밸런서·외부 서버 IP)를 헬스체크하고, 그 결과에 따라 DNS 벤더 API로 DNS 레코드를 동적으로 갱신하는 서비스입니다.

> **현재 상태:** 도메인 모델, SQLite 저장소, 유스케이스(레코드·타겟·연결 관계·헬스체크), 교체 가능한 헬스체크 어댑터(HTTP/HTTPS/TCP/gRPC), 주기 헬스체크, DNS 벤더(Cloudflare, AWS Route 53, Google Cloud DNS, Azure DNS) 레코드 CRUD, 헬스체크 직후 DNS 벤더에 반영하는 동기화, 이력 관리, REST API(OpenAPI 명세 포함), 사용자 인증·역할 기반 인가, 웹 관리 UI, 서버 수명 주기(graceful shutdown)까지 구현되어 있고 Go 코드 테스트 커버리지는 100%입니다.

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
| Application | `internal/app` | 유스케이스. 레코드·타겟·연결·헬스체크·동기화·이력·인증·사용자 관리 (아래 참고) |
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

## 도메인 모델

DNS 레코드(`Record`)와 그 레코드가 가리키는 IP(`Target`)는 **N:M 관계**입니다. 하나의 레코드는 여러 IP를 가질 수 있고, 하나의 IP는 여러 레코드에서 공유될 수 있습니다. 예를 들어 같은 Istio Gateway 노드 IP를 `api.example.com`과 `web.example.com`이 함께 가리킬 수 있습니다.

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

벤더에 종속되지 않는 DNS 레코드입니다.

| 필드 | 설명 |
|---|---|
| `ID` | UUID |
| `Name` | FQDN (예: `api.example.com`) |
| `Type` | `RecordType` |
| `Value` | 타입별 부가 정보 (CNAME 대상, MX 우선순위 등). A/AAAA는 IP를 `Targets`로 표현 |
| `TTL` | 초 단위, 기본 300 |
| `Targets` | 이 레코드에 연결된 IP 목록 |

- `NewRecord(name, type, value, ttl)`: UUID와 생성·수정 시각(UTC)을 채워 생성
- `Validate()` 규칙
  - `Name` 필수, `Type`은 지원하는 `RecordType`, `TTL > 0`
  - 각 Target은 `Target.Validate()`와 `CheckTarget()` 통과
- `CheckTarget(t)`: 이 레코드가 타겟을 가질 수 있는지 확인 (연결 유스케이스에서도 사용)
  - `Targets`는 A/AAAA 레코드만 가질 수 있음
  - A 레코드의 Target은 IPv4, AAAA 레코드의 Target은 IPv6

### Target

DNS 레코드가 가리킬 수 있는 단일 공인 IP입니다. `Record`에 종속되지 않는 독립 엔티티이며 IP는 전역에서 유일합니다.

| 필드 | 설명 |
|---|---|
| `IP` | 공인 IP 주소 (유일) |
| `SourceKind` | IP 출처 종류 |
| `SourceID` | 출처별 식별자 (예: K8s 노드 이름) |

| `HealthCheck` | 헬스체크 명세 (`nil`이면 검사 안 함) |
| `Health` | 최근 검사 상태 (`unknown` / `healthy` / `unhealthy`, 검사 시각, 실패 사유) |

- `NewTarget(ip, kind, id)`: IP를 정규화된 표기로 저장 (예: `2001:DB8::1` → `2001:db8::1`). 같은 IP가 다른 표기로 중복 저장되는 것을 막습니다.
- `Validate()`: 파싱 가능한 IP이고 정규화된 표기일 것, `SourceKind`가 유효할 것, `HealthCheck`가 있으면 유효할 것
- `IsServing()`: DNS 응답에 넣어도 되는지 여부. **`unhealthy`만 제외**합니다. 검사 설정이 없거나 아직 검사 전(`unknown`)이면 포함해서, 기동 직후 모든 IP가 빠지는 일을 막습니다. `Record.ServingTargets()`는 이 기준으로 걸러낸 타겟 목록입니다.

### 값 타입

| 타입 | 값 |
|---|---|
| `RecordType` | `A`, `AAAA`, `CNAME`, `MX`, `TXT`, `SRV`, `NS`, `PTR` |
| `SourceKind` | `k8s_node`, `load_balancer`, `external` |
| `HealthCheckKind` | `http`, `https`, `tcp`, `grpc` |
| `HealthStatus` | `unknown`, `healthy`, `unhealthy` |

### ProviderRecord

DNS 벤더(Cloudflare 등)에 실제로 존재하는 레코드 한 건입니다. 내부 `Record`는 IP(Target)를 여러 개 가지지만, 벤더 레코드는 값(`Content`)을 **하나만** 가집니다. 예를 들어 `api.example.com A [ip1, ip2]`는 벤더에서 레코드 2건입니다.

| 필드 | 설명 |
|---|---|
| `ID` | 벤더가 부여한 식별자 (생성 전에는 빈 값) |
| `Name`, `Type`, `TTL` | 레코드 이름, 타입, TTL(초). Cloudflare는 TTL `1`을 자동으로 해석 |
| `Content` | A/AAAA는 IP, CNAME은 대상 도메인, TXT는 텍스트 등 |
| `Comment` | 벤더 레코드 메모. 동기화가 관리 표시(`managed-by: kube-dynamic-dns`)로 사용 |

- `Validate()`: `Name`·`Content` 필수, 지원하는 `Type`, `TTL > 0`. A는 IPv4, AAAA는 IPv6 (`Record.CheckTarget`과 같은 규칙)

### 저장소 포트 (`internal/port`)

| 인터페이스 | 메서드 | 비고 |
|---|---|---|
| `RecordRepository` | `Create`, `GetByID`, `List`, `Update`, `Delete` | 레코드 저장 시 `Targets`도 함께 upsert하고 연결. `Update`는 연결 관계를 전체 교체 |
| `TargetRepository` | `Create`, `GetByID`, `GetByIP`, `List`, `Delete`, `UpdateHealthCheck`, `UpdateHealth` | IP 기준 upsert. 이미 있는 IP면 기존 행(ID, 헬스체크 설정 포함)을 유지하고 그 값으로 인자 `target`을 채움. `UpdateHealthCheck`는 상태를 `unknown`으로 초기화 |
| `HealthChecker` | `Check(ctx, addr, spec)` | 한 가지 방식으로 대상을 검사. 정상이면 `nil` |
| `DNSProvider` | `ListRecords`, `GetRecord`, `CreateRecord`, `UpdateRecord`, `DeleteRecord` | DNS 벤더 레코드 관리 (벤더 중립). 목록의 페이지 처리는 구현체가 담당 |

단건 조회·수정·삭제 대상이 없으면 `port.ErrNotFound`를 감싼 오류를 반환합니다. `errors.Is(err, port.ErrNotFound)`로 판별합니다.
| `AssociationRepository` | `Link`, `Unlink`, `ListTargetsByRecord`, `ListRecordsByTarget`, `ReplaceTargets` | Record ↔ Target 연결 관계만 다룸 |

레코드나 타겟을 삭제하면 `record_targets`의 연결 행은 `ON DELETE CASCADE`로 함께 삭제됩니다.

> 저장소는 `Validate()`를 호출하지 않습니다. 검증은 유스케이스 계층이 저장 전에 수행하므로, 저장은 항상 `app`의 서비스를 거치세요.

## 유스케이스 (`internal/app`)

| 서비스 | 메서드 | 설명 |
|---|---|---|
| `RecordService` | `Create`, `Get`, `List`, `Update`, `Delete` | 레코드 관리. 저장 전 `Validate`, `Update`는 `UpdatedAt` 갱신 |
| `TargetService` | `Create`, `Get`, `GetByIP`, `List`, `Delete`, `SetHealthCheck` | 타겟 관리. `GetByIP`는 IP를 정규화해서 조회. `SetHealthCheck(nil)`은 검사 해제 |
| `AssociationService` | `Link`, `Unlink`, `ReplaceTargets`, `TargetsOf`, `RecordsOf` | 연결 관계 관리. 연결 전 레코드·타겟 존재 여부와 `Record.CheckTarget` 규칙 확인. `ReplaceTargets`는 하나라도 위반이면 아무것도 바꾸지 않음 |
| `HealthService` | `CheckTarget`, `CheckAll`, `Run` | 헬스체크 실행·결과 저장. 아래 참고 |
| `DNSRecordService` | `List`, `Get`, `Create`, `Update`, `Delete` | DNS 벤더 레코드 CRUD. 요청 전 `ProviderRecord.Validate`. 벤더 설정이 없으면 `Services.DNSRecords`는 `nil` |
| `SyncService` | `SyncAll` | 내부 레코드와 헬스체크 결과를 DNS 벤더에 반영. 아래 "DNS 동기화" 참고. 벤더 설정이 없으면 `nil` |
| `HistoryService` | `List`, `Prune` | 이력 조회(최신순, 기본 100건·최대 1000건)와 보관 기간 정리. 아래 "이력 관리" 참고 |
| `Reconciler` | `RunOnce`, `Run` | 주기 작업: 헬스체크 → 동기화 → 이력 정리를 한 주기에 순서대로 실행 |
| `AuthService` | `Login`, `Logout`, `AuthenticateSession`, `AuthenticateToken`, `ChangePassword`, `CreateToken`, `ListTokens`, `RevokeToken` | 로그인·세션·API 토큰·본인 비밀번호. 아래 "인증·인가" 참고 |
| `UserService` | `List`, `Get`, `Create`, `Update`, `Delete`, `EnsureAdmin` | 사용자 관리 (admin). 마지막 활성 admin과 자기 자신 보호 |

모든 변경 유스케이스는 **작업이 성공한 뒤에만** 이력을 남깁니다. 요청한 사용자는 컨텍스트(`app.WithActor`)로 전달되어 이력의 `Actor`에 기록됩니다. 이력 저장이 실패해도 본 작업은 성공으로 두고 로그만 남깁니다.

`app.Services`는 이 서비스들을 묶어 어댑터(HTTP 핸들러)에 주입하는 구조체입니다.

## 헬스체크

타겟마다 **어떤 방식으로 검사할지**(`domain.HealthCheck`)를 지정하고, 방식별 실제 구현은 교체 가능한 어댑터(`port.HealthChecker`)가 담당합니다(전략 패턴). `HealthService`는 방식을 모르고 등록부(`port.HealthCheckers`)에서 `Kind`에 맞는 구현을 찾아 실행합니다.

```
TargetService.SetHealthCheck(id, spec) ──▶ targets.health_check (JSON)
                                                     │
HealthService.CheckAll / Run(interval) ──────────────┘
   └─ 등록부[spec.Kind].Check(ctx(timeout), ip, spec)
         ├─ http / https ─▶ HTTPChecker  (응답 코드)
         ├─ tcp          ─▶ TCPChecker   (연결 성공)
         └─ grpc         ─▶ GRPCChecker  (grpc.health.v1 SERVING)
   └─ 결과 ─▶ targets.health_status / checked_at / message
```

### 검사 방식과 명세 필드

| `Kind` | 판단 기준 | 사용하는 필드 |
|---|---|---|
| `http` | `GET http://IP:Port/Path` 응답 코드. `ExpectedStatus`가 없으면 200–399 정상. 리다이렉트는 따라가지 않음 | `Path`(기본 `/`), `ExpectedStatus`, `Host` |
| `https` | `http`와 같고 TLS 사용 | 위 + `InsecureSkipVerify` |
| `tcp` | `IP:Port` TCP 연결 성공 | 없음 |
| `grpc` | `grpc.health.v1.Health/Check` 응답이 `SERVING` | `Service`(빈 값이면 서버 전체), `TLS`, `Host`(authority·SNI), `InsecureSkipVerify` |

공통 필드: `Port`(필수), `Timeout`(0이면 5초).

`Host`는 HTTP의 Host 헤더, TLS의 SNI, gRPC의 `:authority`로 쓰입니다. Istio Gateway처럼 Host 기반으로 라우팅하는 대상은 IP만으로 요청하면 404가 나거나 인증서 검증에 실패하므로 `Host`를 지정해야 합니다.

예: Istio Gateway 노드를 Istio 상태 포트로 검사

```go
targets.SetHealthCheck(ctx, targetID, &domain.HealthCheck{
    Kind: domain.HealthCheckHTTP,
    Port: 15021,
    Path: "/healthz/ready",
})
```

### 실행 규칙

- 헬스 상태가 **바뀔 때만** 이력(`target.health_changed`)을 남깁니다. 매 검사마다 남기지 않습니다.
- `CheckAll`은 명세가 있는 타겟만 최대 8개씩 동시에 검사합니다. 검사 실패는 오류가 아니라 `unhealthy`로 저장되고, 반환 오류는 조회·저장 실패만 담습니다.
- 등록되지 않은 방식이거나 저장된 IP가 잘못되면 `unhealthy`로 저장됩니다.
- 종료 등으로 컨텍스트가 취소돼 중단된 검사 결과는 저장하지 않습니다.
- 서버는 `HEALTH_CHECK_INTERVAL`(기본 30초, `0`이면 끔)마다 `Reconciler`로 검사하고, **검사가 끝나면 바로 DNS 동기화**합니다. 시작 즉시 한 번 실행합니다.

### 새 검사 방식 추가하기

1. `domain.HealthCheckKind`에 상수를 추가하고 `IsValid()`에 등록합니다. 필드 규칙이 필요하면 `HealthCheck.Validate()`에 추가합니다.
2. `internal/adapter/healthcheck`에 `port.HealthChecker`를 구현합니다.
3. `healthcheck.Default()` 등록부에 `Kind → 구현`을 추가합니다.

`HealthService`와 저장소는 바꿀 필요가 없습니다. 기본 구현을 바꾸고 싶다면 `bootstrap.Run`에서 다른 등록부를 주입하면 됩니다.

## Cloudflare DNS

`internal/adapter/dns/cloudflare`가 Cloudflare API v4로 `port.DNSProvider`를 구현합니다. 클라이언트 하나가 Zone 하나를 관리합니다.

| 동작 | API |
|---|---|
| 목록 | `GET /zones/{zone}/dns_records?name.exact=&type=&page=&per_page=100` (모든 페이지를 이어서 조회) |
| 조회 | `GET /zones/{zone}/dns_records/{id}` |
| 생성 | `POST /zones/{zone}/dns_records` |
| 수정 | `PUT /zones/{zone}/dns_records/{id}` (전체 덮어쓰기) |
| 삭제 | `DELETE /zones/{zone}/dns_records/{id}` |

- **인증:** API Token(`Authorization: Bearer`)을 씁니다. 토큰에는 해당 Zone의 **Zone → DNS → Edit** 권한이 필요합니다. 오류 메시지와 로그에는 토큰을 남기지 않습니다.
- **오류:** HTTP 404(예: 코드 81044 "Record does not exist")는 `port.ErrNotFound`로 바뀝니다. 그 밖의 실패는 Cloudflare 오류 코드와 메시지를 담아 반환합니다(예: 81058 동일 레코드 존재).
- **프록시:** `CLOUDFLARE_PROXIED=true`면 A/AAAA/CNAME을 프록시(주황 구름) 레코드로 만들고 TTL을 자동(`1`)으로 보냅니다. 다른 타입에는 `proxied`를 보내지 않습니다.
  - 주의: 프록시 레코드는 DNS 응답에 원본 IP가 아니라 Cloudflare IP가 나갑니다. 헬스체크 결과로 원본 IP를 빼고 넣는 용도라면 보통 `false`가 맞습니다.

```go
rec, err := services.DNSRecords.Create(ctx, domain.ProviderRecord{
    Name: "api.example.com", Type: domain.RecordTypeA, Content: "203.0.113.10", TTL: 300,
})
```

## AWS Route 53 · Google Cloud DNS · Azure DNS

`DNS_PROVIDER`로 벤더를 고릅니다. 세 벤더는 Cloudflare와 달리 레코드를 **이름+타입 묶음(RRSet)** 단위로 다루고, 값별 ID와 메모(comment)가 없습니다. 그래서 `internal/adapter/dns/rrset`이 RRSet API 위에서 `port.DNSProvider`(값 하나 = 레코드 하나)를 구현하고, 벤더 어댑터는 RRSet 조회·변경(`rrset.Backend`)만 제공합니다.

- **ID:** 이름·타입·값을 base64url로 인코딩한 문자열입니다. 값이 바뀌면 ID도 바뀝니다.
- **TTL:** RRSet의 값들은 TTL을 공유합니다. 값 하나를 만들거나 고치면 같은 RRSet 전체의 TTL이 그 값으로 바뀝니다.
- **Comment(관리 표시):** 같은 존의 레지스트리 TXT 레코드 `_kdd-<타입>.<이름>`(와일드카드는 `_kdd-<타입>-wildcard.<나머지>`)에 값별로 저장합니다. 동기화는 이 값별 관리 표시를 보고 판단하므로, 같은 RRSet에 사람이 넣은 값은 지우지 않습니다. 레지스트리 레코드는 목록에 나오지 않고, 이 이름으로는 레코드를 만들 수 없습니다(409).
- **값 형식:** MX는 `"<우선순위> <호스트>"`, SRV는 `"<우선순위> <가중치> <포트> <대상>"`, TXT는 따옴표 없는 원문입니다. 도메인 끝의 점은 붙이지 않습니다(어댑터가 붙이고 뗍니다).
- 변경은 읽기 → 메모리에서 수정 → 바뀐 RRSet만 쓰기로 처리하며, 한 프로세스 안에서는 순서대로 실행됩니다.

| 벤더 | 패키지 | 적용 방식 | 인증 | 필요한 권한 |
|---|---|---|---|---|
| AWS Route 53 | `route53` | ChangeBatch 한 번으로 원자적 적용 (UPSERT/DELETE) | AWS SDK 기본 체인: 환경 변수, EKS IRSA·Pod Identity, 공유 설정 파일, 인스턴스 역할 | `route53:ListResourceRecordSets`, `route53:ChangeResourceRecordSets` |
| Google Cloud DNS | `google` | Change 한 번으로 원자적 적용 (deletions + additions) | Application Default Credentials: `GOOGLE_APPLICATION_CREDENTIALS`, GKE Workload Identity, 메타데이터 서버 | `roles/dns.admin` 또는 `dns.resourceRecordSets.*`·`dns.changes.create` |
| Azure DNS | `azure` | RRSet마다 PUT/DELETE (원자적이지 않음) | Entra ID 서비스 주체: 클라이언트 비밀 또는 AKS Workload Identity(`AZURE_FEDERATED_TOKEN_FILE`) | DNS Zone의 "DNS Zone Contributor" |

제약:

- Route 53의 별칭(Alias) 레코드와 라우팅 정책(SetIdentifier) 레코드는 다루지 않습니다(목록에서 빠짐).
- Azure DNS의 CNAME RRSet은 값을 하나만 가질 수 있습니다. RRSet을 다시 쓸 때 레코드 집합의 metadata는 유지되지 않습니다. SOA·CAA 등 지원하지 않는 타입은 목록에서 빠집니다.
- 레코드 하나를 바꿀 때마다 존 전체 RRSet 목록을 조회합니다. 아주 큰 존에서는 API 호출량에 주의하세요.

## 주기 작업 (`Reconciler`)

`HEALTH_CHECK_INTERVAL`마다 한 주기에 다음을 **순서대로** 실행합니다. 헬스체크 결과가 같은 주기 안에서 바로 DNS에 반영되므로, 장애가 DNS에서 빠지기까지 최대 한 주기(+ 검사 시간)가 걸립니다.

```
┌─────────────── 한 주기 (HEALTH_CHECK_INTERVAL) ───────────────┐
│ 1. HealthService.CheckAll  → health_status 저장, 변화 시 이력    │
│ 2. SyncService.SyncAll     → DNS 벤더 반영, 변경마다 이력         │  (DNS 벤더 설정 시)
│ 3. HistoryService.Prune    → HISTORY_RETENTION 지난 이력 삭제    │  (보관 기간 > 0일 때)
└──────────────────────────────────────────────────────────────┘
```

- 단계별 오류는 로그로 남기고 다음 단계를 계속합니다. 예를 들어 헬스체크 일부가 저장에 실패해도, 저장된 결과로 동기화는 진행합니다.
- `HEALTH_CHECK_INTERVAL=0`이면 세 단계를 모두 끕니다.

## DNS 동기화

`SyncService`가 내부 A/AAAA 레코드의 **정상 IP 목록**(`Record.ServingTargets()`)을 DNS 벤더 레코드와 맞춥니다. 헬스체크가 IP를 unhealthy로 바꾸면 같은 주기의 동기화에서 벤더 레코드가 빠지고, 회복하면 다시 들어갑니다.

```
HealthService ──(health_status)──▶ SQLite ──Record.ServingTargets()──┐
                                                                    ▼
DNS 벤더 ──ListRecords(전체)──▶ SyncService.plan ──▶ create → update → delete ──▶ DNS 벤더
```

### 안전 규칙

| 상황 | 동작 |
|---|---|
| 원하는 IP가 벤더에 없음 | 관리 표시(`comment: managed-by: kube-dynamic-dns`)를 달아 **생성** |
| 원하는 IP와 같은 값의 **수동** 레코드가 있음 | 새로 만들지 않고 관리 표시를 붙이고 TTL을 맞춰 **편입** (기존 메모는 `메모 \| 표시`로 보존) |
| 관리 레코드인데 원하는 IP에 없음 (unhealthy, 연결 해제, 중복) | **삭제** |
| **수동** 레코드인데 원하는 IP에 없음 | **건드리지 않음**. `SyncResult.Unmanaged`와 경고 로그로 보고 |
| 레코드의 IP가 **모두** unhealthy | 전부 빼지 않고 **전체 IP 유지** (fail-open). 경고 로그 |
| 타겟이 하나도 연결되지 않은 레코드 | 해당 이름의 관리 레코드 삭제 (수동 레코드는 유지) |
| 로컬에서 레코드 삭제 | 그 이름의 관리 레코드 삭제 |
| 관리 레코드의 TTL이 다름 | 수정. 단 벤더 자동 TTL(`1`, 프록시 레코드 등)은 그대로 |
| A/AAAA가 아닌 레코드 | 동기화하지 않음 |

- **삭제는 관리 표시가 있는 레코드에만** 일어납니다. 기존 Zone에 처음 연결해도 사람이 만든 레코드는 지워지지 않습니다.
- 이름은 대소문자와 끝의 `.`을 무시하고, IP는 정규화해서 비교합니다.
- 같은 이름·타입의 로컬 레코드가 여러 개면 IP는 합치고 TTL은 가장 짧은 값을 씁니다.
- 변경은 생성 → 수정 → 삭제 순서로 적용해, 교체 중 레코드가 비는 순간을 줄입니다. 하나가 실패해도 나머지는 계속 적용하고, 실패는 결과와 로그에 남습니다.
- `SYNC_DRY_RUN=true`면 변경을 계산해 로그로만 남깁니다(이력도 남기지 않음). 실제 Zone에 처음 연결할 때 먼저 dry-run으로 계획을 확인하길 권합니다.
- 적용한 변경은 성공·실패 모두 이력(`dns.created/updated/deleted`, 실패 시 `error`)에 남습니다.

### 동기화 상태 확인

동기화 실패(예: 벤더 토큰 만료, 토큰의 IP 제한)는 DNS가 갱신되지 않는 원인이지만 로그만 봐서는 놓치기 쉽습니다. 그래서 실행 현황을 세 곳에서 볼 수 있습니다.

| 어디서 | 내용 |
|---|---|
| 웹 UI | **DNS 벤더** 화면의 "동기화 상태" 카드(상태, 마지막 실행·성공 시각, 마지막 오류, 마지막 결과). 실패 중이면 어느 화면에서든 사이드바의 DNS 벤더 메뉴에 경고(`!`)가 붙습니다 |
| REST API | `GET /api/v1/dns/status` (viewer 이상) |
| Prometheus | `GET /metrics` (인증 없음, `METRICS_ENABLED=false`로 끔) |

```jsonc
// GET /api/v1/dns/status
{
  "dry_run": false,
  "runs": 120, "failures": 3, "consecutive_failures": 3,   // consecutive_failures > 0 이면 실패 중
  "last_run_at": "2026-11-27T13:48:43Z",
  "last_success_at": "2026-11-27T13:47:13Z",
  "last_error": "cloudflare GET dns_records: status 401: 10000: Authentication error",
  "last_result": { "changes": 0, "failed_changes": 0, "unmanaged": 0, "fail_open": [] }
}
```

- 주기 동기화와 `POST /dns/sync`(dry_run 제외)를 집계합니다. 계획만 계산하는 `?dry_run=true`는 넣지 않습니다.
- 현황은 프로세스 메모리에만 있어 **재시작하면 초기화**됩니다. 지난 변경 내역은 이력(`dns.*`)에 남습니다.

| 메트릭 | 타입 | 설명 |
|---|---|---|
| `kdd_uptime_seconds` | gauge | 서버 기동 후 경과 시간 |
| `kdd_targets{status}` | gauge | 헬스 상태별 타겟 수 (`healthy`/`unhealthy`/`unknown`) |
| `kdd_target_serving{ip}` | gauge | 타겟이 DNS에 포함되면 1, unhealthy라 빠지면 0 |
| `kdd_dns_sync_enabled` | gauge | DNS 벤더 설정 여부. 0이면 아래 메트릭은 내보내지 않음 |
| `kdd_dns_sync_dry_run` | gauge | `SYNC_DRY_RUN` 여부 |
| `kdd_dns_sync_runs_total` / `kdd_dns_sync_failures_total` | counter | 동기화 실행·실패 횟수 |
| `kdd_dns_sync_consecutive_failures` | gauge | 마지막 성공 이후 연속 실패 횟수 |
| `kdd_dns_sync_last_run_timestamp_seconds` / `kdd_dns_sync_last_success_timestamp_seconds` | gauge | 마지막 실행·성공 시각 (Unix 초, 없으면 0) |
| `kdd_dns_sync_changes_total{action,result}` | counter | 벤더 레코드 변경 수 (`create`/`update`/`delete` × `applied`/`failed`) |
| `kdd_dns_sync_unmanaged_records` / `kdd_dns_sync_fail_open_records` | gauge | 마지막 동기화에서 건드리지 않은 수동 레코드 수 / fail-open으로 유지한 레코드 수 |

알림 규칙 예: `kdd_dns_sync_consecutive_failures > 2`(동기화가 계속 실패), `time() - kdd_dns_sync_last_success_timestamp_seconds > 300`(5분 넘게 성공 없음), `kdd_target_serving == 0`(DNS에서 빠진 IP).

> `/metrics`는 타겟 IP를 인증 없이 내보냅니다. 서비스를 클러스터 밖에 노출한다면 이 경로를 막거나 `METRICS_ENABLED=false`로 끄세요.

## 이력 관리

운영 중 일어난 일을 `events` 테이블에 남기고 조회합니다.

| 종류 (`Kind`) | 언제 | 대상(`Subject`) | 내용(`Message` / `Error`) |
|---|---|---|---|
| `record.created` / `record.updated` / `record.deleted` | 레코드 생성·수정·삭제 | 레코드 이름 | 타입, TTL, 값, 타겟 IP 목록 |
| `target.created` / `target.deleted` | 타겟 생성(새 IP일 때만)·삭제 | IP | 출처 |
| `target.health_check_changed` | 헬스체크 명세 변경·해제 | IP | 명세 요약 |
| `target.health_changed` | 헬스 상태 **변화** | IP | `healthy → unhealthy` / 실패 사유 |
| `link.created` / `link.removed` / `link.replaced` | 연결 관계 변경 | 레코드 이름 | 타겟 IP |
| `dns.created` / `dns.updated` / `dns.deleted` | 동기화가 벤더에 적용한 변경 | `타입 이름 값` | 변경 이유 / 실패 사유 |
| `user.created` / `user.updated` / `user.deleted` | 사용자 관리 | 사용자 이름 | 역할, 변경 내용 (`role viewer → editor`, `disabled=true`, `password reset`) |
| `user.password_changed` | 본인 비밀번호 변경 | 사용자 이름 | |
| `auth.login` / `auth.login_failed` | 로그인 성공·실패 | 사용자 이름 | 실패 사유 (`unknown user`, `wrong password`, `user is disabled`) |
| `token.created` / `token.revoked` | API 토큰 발급·폐기 | 토큰 이름 | 소유자 |

- `SubjectID`에는 레코드·타겟·사용자 UUID 또는 벤더 레코드 ID가 들어가므로, 한 대상의 이력을 모아 볼 수 있습니다.
- `Actor`는 작업한 사용자 이름입니다. 주기 작업(헬스체크·동기화)처럼 시스템이 한 일은 비어 있습니다.
- 실패한 관리 작업은 이력을 남기지 않습니다. 동기화 변경은 실패도 남깁니다(`Error`).

```go
// 특정 타겟의 최근 헬스 상태 변화
events, err := services.History.List(ctx, port.HistoryFilter{
    Kind:      domain.EventHealthChanged,
    SubjectID: targetID.String(),
    Since:     time.Now().Add(-24 * time.Hour),
    Limit:     50,
})
```

- **조회:** `Kind`, `SubjectID`, `Actor`, 기간(`Since` 포함 ~ `Until` 미포함)으로 거르고 최신순으로 반환합니다. `Limit`은 기본 100, 최대 1000입니다.
- **보관:** `HISTORY_RETENTION`(기본 `720h` = 30일)보다 오래된 이력은 주기 작업에서 삭제됩니다. `0`이면 영구 보관합니다.

## 인증·인가

### 사용자와 역할

사용자는 SQLite `users` 테이블에 bcrypt 해시로 저장됩니다. 역할은 세 단계이며 상위 역할은 하위 권한을 모두 가집니다.

| 역할 | 할 수 있는 일 |
|---|---|
| `viewer` | 조회 (레코드, 타겟, 이력, DNS 벤더 레코드) |
| `editor` | viewer + 레코드·타겟·연결·헬스체크·DNS 벤더 레코드 변경, 즉시 헬스체크, 동기화 |
| `admin` | editor + 사용자 관리 |

본인 정보·비밀번호·API 토큰(`/auth/*`)은 모든 역할이 쓸 수 있습니다. 역할 확인은 HTTP 어댑터의 라우트 그룹(`requireRole`)에서 하고, OpenAPI 명세에는 작업마다 `x-required-role`로 적혀 있습니다.

- **보호 규칙:** 자기 자신의 역할 변경·비활성화·삭제는 거부됩니다. 활성 admin이 한 명도 남지 않게 되는 변경도 거부됩니다(400).
- **즉시 반영:** 사용자를 비활성화하거나 비밀번호를 재설정하면 그 사용자의 세션이 모두 끊기고 API 토큰도 거부됩니다.
- **첫 admin:** 사용자가 한 명도 없을 때 `ADMIN_PASSWORD`를 주고 기동하면 `ADMIN_USERNAME`(기본 `admin`)으로 admin을 만듭니다. 사용자가 이미 있으면 무시하므로, 첫 로그인 후 비밀번호를 바꾸고 이 값은 지워도 됩니다. 사용자도 `ADMIN_PASSWORD`도 없으면 경고 로그를 남깁니다.

### 인증 방식

| 방식 | 용도 | 전달 | 비고 |
|---|---|---|---|
| 세션 쿠키 | 웹 UI | `kdd_session` 쿠키 (HttpOnly, SameSite=Strict, `COOKIE_SECURE`면 Secure) | 유효 기간 `SESSION_TTL`(기본 12h). GET이 아닌 요청은 `X-CSRF-Token` 헤더 필요 |
| API 토큰 | 자동화 (CI, 스크립트) | `Authorization: Bearer kdd_…` | 사용자가 발급, 그 사용자의 역할로 동작. 만료 지정 가능 |

- **토큰 저장:** 세션 토큰과 API 토큰은 원문 대신 SHA-256 해시만 저장합니다. API 토큰 원문은 발급 응답에서 한 번만 보여 줍니다.
- **CSRF 방어:** 로그인 응답과 `GET /auth/me`가 `csrf_token`을 돌려줍니다. 쿠키로 인증한 요청이 상태를 바꿀 때 이 값을 `X-CSRF-Token` 헤더로 보내야 하며, 없거나 다르면 403입니다. 로그인 요청도 `Content-Type: application/json`만 받습니다(다른 사이트의 폼 전송 방지).
- **무차별 대입 방어:** 같은 사용자 이름으로 15분 안에 5번 실패하면 15분 동안 로그인을 막습니다(429).
  - 실패 기록은 프로세스 메모리에 두므로 재시작하면 초기화됩니다.
  - 없는 사용자도 같은 시간이 걸리도록 해시를 비교해, 응답만으로 계정 존재 여부를 알 수 없게 합니다.
- **비밀번호 변경:** 본인 비밀번호를 바꾸면 지금 쓰는 세션을 뺀 다른 세션이 모두 끊깁니다.
- **보안 헤더:** 모든 응답에 `Content-Security-Policy`(같은 출처 스크립트만), `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy`를 붙입니다.

> 운영에서는 HTTPS(Ingress 등) 뒤에 두고 `COOKIE_SECURE=true`로 설정하세요. `APP_ENV=prod`에서는 `COOKIE_SECURE`가 `true`가 아니면 기동하지 않습니다.

## 웹 UI

`web/`의 React SPA를 빌드하면 `web/dist`가 Go 바이너리에 포함되어 서버 주소(`/`)에서 바로 열립니다. `/api/`가 아닌 경로는 정적 파일 또는 `index.html`(클라이언트 라우팅)로 응답합니다.

| 화면 | 내용 |
|---|---|
| 로그인 | 사용자 이름·비밀번호 |
| 레코드 | 목록(타겟 IP·헬스 상태), 생성, 상세에서 수정·삭제, 타겟 연결·해제·새 IP 추가 |
| 타겟 | 목록(헬스 상태·실패 사유·마지막 검사), 생성, 상세에서 헬스체크 설정(방식별 입력)·즉시 검사·해제, 연결된 레코드 |
| DNS 벤더 | Cloudflare 레코드 목록(동기화/수동 구분)·생성·수정·삭제, 동기화 미리 보기·적용 |
| 이력 | 종류·작업자·대상·개수로 거르기 |
| 사용자 (admin) | 생성, 역할 변경, 비활성화, 비밀번호 재설정, 삭제 |
| 내 계정 | 비밀번호 변경, API 토큰 발급(원문 1회 표시)·폐기 |

역할에 맞지 않는 버튼은 숨기며, 실제 권한 확인은 서버가 합니다.

```bash
# 빌드 (결과: web/dist → 다음 go build에 포함)
cd web && npm ci && npm run build

# 개발: Go 서버(58080)를 띄운 상태에서 Vite 개발 서버 실행 (API는 프록시)
go run ./cmd/server          # 다른 터미널
cd web && npm run dev        # http://localhost:5173
```

빌드하지 않으면 `web/dist`에는 `.gitkeep`만 있어 `/`가 `web UI is not built` 안내를 응답합니다. API는 그대로 동작합니다. `scripts/build.sh`는 웹 UI와 서버를 한 번에 빌드합니다.

## 테스트

테스트는 프로덕션 코드와 분리해 `test/` 디렉터리에 둡니다. 모든 테스트는 외부 패키지(`xxx_test`)로 작성되어 **공개 API만으로** 검증합니다.

```
test/
├── testutil/          # 공용 헬퍼 (임시 DB, 실패 트리거 주입, 환경 변수 격리, 빈 포트, 가짜 Cloudflare·Route 53·Cloud DNS·Azure DNS API 서버)
├── domain/            # Record/Target 검증 규칙, IP 정규화
├── config/            # 설정 우선순위, 기본값, 오류
├── app/               # 유스케이스 (실제 SQLite + 가짜 HealthChecker·가짜 Cloudflare). 동기화 안전 규칙, 이력 기록, 주기 작업, 로그인 잠금·세션·토큰·admin 보호 포함
├── adapter/
│   ├── dns/cloudflare/ # 가짜 Cloudflare 서버로 CRUD·페이지 처리·필터·프록시·오류 처리 검증
│   ├── dns/rrset/     # RRSet 공통 계층 (값별 ID·Comment 레지스트리·와일드카드·rdata 변환)
│   ├── dns/route53/   # 가짜 Route 53 서버로 CRUD·페이지 처리·별칭 제외·이름 이스케이프·오류
│   ├── dns/google/    # 가짜 Cloud DNS 서버(서비스 계정 토큰 발급 포함)로 CRUD·페이지 처리·오류
│   ├── dns/azure/     # 가짜 ARM·Entra ID 서버로 타입별 변환·클라이언트 비밀·Workload Identity·오류
│   ├── healthcheck/   # 실제 HTTP·HTTPS·TCP·gRPC(평문·TLS) 서버를 띄워 검사기 검증
│   ├── http/          # REST API 전 엔드포인트 (정상·400/401/403/404/409/415/429/500/502/503), 인증·CSRF·역할, 웹 UI 서빙, OpenAPI 명세 계약 검사
│   └── sqlite/        # 저장소 CRUD, 공유 IP 처리, 헬스 컬럼, 이력 조회·정리, 사용자·세션·토큰, 오류 경로
├── bootstrap/         # bootstrap.Run 기동·첫 admin 생성·graceful shutdown·기동 실패
└── e2e/               # 실제 바이너리 빌드 후 SIGTERM 종료, 설정 오류 시 종료 코드 1
```

```bash
# 전체 테스트
go test ./test/...

# 커버리지 집계 (cmd/ + internal/ + web/, 100% 미만이면 실패)
./scripts/coverage.sh
# 결과: coverage/coverage.out, coverage/coverage.html
```

- `coverage.sh`는 테스트가 실행한 코드와 e2e 테스트가 띄운 서버 바이너리(`go build -cover`)의 커버리지를 합산하므로 `main` 패키지까지 집계됩니다. 기준치는 `MIN_COVERAGE` 환경 변수로 바꿀 수 있습니다.
- 저장소 오류 경로는 실제 SQLite에 트리거(`RAISE(ABORT)`), 깨진 데이터, 취소된 컨텍스트를 주입해 검증합니다(`testutil.FailOn` 등).

### 웹 UI 테스트

웹 UI 테스트는 `web/test/`에 있으며 두 단계입니다.

```
web/test/
├── unit/              # 컴포넌트 테스트 (Vitest + Testing Library, jsdom)
│   ├── server.ts      # fetch를 가로채는 가짜 API 서버 ("METHOD /path" → 응답), 등록 안 된 요청은 테스트 실패
│   ├── render.tsx     # 라우터·인증을 포함한 앱 전체를 역할별로 띄우는 헬퍼
│   ├── fixtures.ts    # 사용자·레코드·타겟 등 테스트 데이터
│   └── *.test.ts(x)   # api 클라이언트, 훅, 로그인·라우팅·역할별 화면, 화면별 생성·수정·삭제·오류 처리
└── e2e/               # E2E 테스트 (Playwright + 실제 Go 서버)
    ├── server.mjs     # 웹 UI·바이너리 빌드 후 빈 DB로 서버 기동 (포트 58090, Cloudflare 없음)
    └── app.spec.ts    # 로그인 실패, 사용자 생성, 레코드·IP·헬스체크, viewer 제한, API 토큰, CSRF, 비밀번호 변경, 비활성화 시 세션 끊김
```

```bash
cd web
npm test                 # 컴포넌트 테스트
npm run test:coverage    # 커버리지 (src/ 100% 미만이면 실패, 결과: web/coverage/)
npm run test:e2e         # E2E (설치된 Google Chrome 사용)
npm run typecheck        # 앱·테스트 타입 검사
```

- 컴포넌트 테스트는 화면을 실제 앱과 같은 라우터·인증 상태로 띄우고, 사용자가 하듯 클릭·입력한 뒤 보낸 요청 본문과 화면을 검사합니다. 네트워크는 쓰지 않습니다.
- E2E는 `web/.e2e/`(git 제외)에 빈 DB를 만들어 서버를 띄우고 시나리오를 순서대로 실행합니다. 헬스체크 대상은 서버 자신(127.0.0.1)이라 외부로 나가는 요청이 없습니다. 이미 빌드했다면 `E2E_SKIP_BUILD=1`로 빌드를 건너뜁니다.
- CI처럼 Chrome이 없는 환경에서는 `npx playwright install chromium` 후 `E2E_CHANNEL=chromium npm run test:e2e`로 실행합니다. 포트는 `E2E_PORT`로 바꿀 수 있습니다.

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
├── test/                                # 테스트 (아래 "테스트" 참고)
├── scripts/
│   ├── build.sh                         # 웹 UI + 서버 빌드
│   └── coverage.sh                      # 커버리지 집계
├── data/                                # SQLite 파일 (git 제외)
├── .env.dev                             # 개발 환경 변수
├── go.mod
└── go.sum
```

## 빠른 시작

### 요구 사항

- Go 1.27 이상 (CGO 불필요)
- 웹 UI를 빌드하려면 Node.js 20 이상

### 실행

```bash
go run ./cmd/server
```

`APP_ENV`가 비어 있으면 `dev`로 간주하고 `.env.dev`를 읽어 `http://localhost:58080`에서 시작합니다. 첫 실행 시 `./data/app.db`가 생성되고 마이그레이션이 적용됩니다.

`.env.dev`에는 개발용 `ADMIN_PASSWORD`가 들어 있어, 사용자가 없으면 `admin` / `dev-admin-password`로 로그인할 수 있습니다. 웹 UI를 쓰려면 먼저 `cd web && npm ci && npm run build`로 빌드하세요.

```bash
# 운영: 웹 UI와 서버를 함께 빌드
./scripts/build.sh            # 결과: bin/kube-dynamic-dns
APP_ENV=prod COOKIE_SECURE=true ADMIN_PASSWORD='<첫 admin 비밀번호>' ./bin/kube-dynamic-dns
```

### 헬스체크

```bash
curl http://localhost:58080/healthz
# {"status":"ok","time":"2026-11-24T00:00:00Z","uptime":"1.23s"}
```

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

## 데이터베이스

### 연결 설정

`sqlite.Open()`은 커넥션마다 적용되도록 DSN에 PRAGMA를 넣습니다.

| 설정 | 목적 |
|---|---|
| `journal_mode(WAL)` | 쓰기 중에도 읽기 가능 |
| `synchronous(NORMAL)` | WAL에서 안전하면서 빠른 동기화 수준 |
| `busy_timeout(5000)` | 잠금 시 최대 5초 대기 |
| `foreign_keys(1)` | 외래 키 및 CASCADE 활성화 |
| `_txlock=immediate` | 트랜잭션 시작 시 쓰기 잠금 확보 |

### 스키마

**`records`**: DNS 레코드

| 컬럼 | 타입 | 설명 |
|---|---|---|
| `id` | TEXT PK | UUID |
| `name` | TEXT | 레코드 이름 |
| `type` | TEXT | 레코드 타입 |
| `value` | TEXT | 타입별 부가 정보, 기본 `''` |
| `ttl` | INTEGER | 기본 300 |
| `created_at` / `updated_at` | TEXT | RFC3339 |

인덱스: `idx_records_name_type (name, type)` (비유일)

**`targets`**: IP 타겟

| 컬럼 | 타입 | 설명 |
|---|---|---|
| `id` | TEXT PK | UUID |
| `ip` | TEXT | 공인 IP (`idx_targets_ip` 유일 인덱스) |
| `source_kind` | TEXT | 기본 `external` |
| `source_id` | TEXT | 기본 `''` |
| `created_at` | TEXT | RFC3339 |
| `health_check` | TEXT | 헬스체크 명세 JSON, `''`이면 없음 (마이그레이션 2) |
| `health_status` | TEXT | `unknown` / `healthy` / `unhealthy`, 기본 `unknown` |
| `health_checked_at` | TEXT | 최근 검사 시각 RFC3339, `''`이면 미검사 |
| `health_message` | TEXT | 최근 실패 사유 |

**`events`**: 이력 (마이그레이션 3)

| 컬럼 | 타입 | 설명 |
|---|---|---|
| `id` | TEXT PK | UUID |
| `kind` | TEXT | 이벤트 종류 |
| `subject_id` / `subject` | TEXT | 대상 식별자 / 사람이 읽을 이름 |
| `message` / `error` | TEXT | 내용 / 실패 사유 |
| `occurred_at` | TEXT | 발생 시각. 고정 길이 UTC(나노초 9자리)라 문자열 정렬 = 시간 정렬 |

인덱스: `occurred_at`, `(subject_id, occurred_at)`, `(kind, occurred_at)`

`actor` 컬럼(작업한 사용자 이름, 마이그레이션 4)이 추가되었습니다.

**`users`**: 사용자 (마이그레이션 4)

| 컬럼 | 타입 | 설명 |
|---|---|---|
| `id` | TEXT PK | UUID |
| `username` | TEXT UNIQUE | 소문자로 정규화 |
| `password_hash` | TEXT | bcrypt |
| `role` | TEXT | `admin` / `editor` / `viewer` |
| `disabled` | INTEGER | 1이면 로그인·토큰 사용 불가 |
| `created_at` / `updated_at` | TEXT | RFC3339 |

**`sessions`**: 웹 로그인 세션 (마이그레이션 4)

| 컬럼 | 타입 | 설명 |
|---|---|---|
| `token_hash` | TEXT PK | 세션 토큰의 SHA-256 (원문은 쿠키에만) |
| `user_id` | TEXT FK → `users.id` | `ON DELETE CASCADE` |
| `csrf_token` | TEXT | 상태 변경 요청에 필요한 값 |
| `created_at` / `expires_at` | TEXT | RFC3339. 만료된 세션은 로그인 때 정리 |

**`api_tokens`**: API 토큰 (마이그레이션 4)

| 컬럼 | 타입 | 설명 |
|---|---|---|
| `id` | TEXT PK | UUID |
| `user_id` | TEXT FK → `users.id` | `ON DELETE CASCADE` |
| `name` | TEXT | 토큰 이름 |
| `token_hash` | TEXT UNIQUE | 토큰의 SHA-256 |
| `hint` | TEXT | 식별용 원문 앞부분 (`kdd_ABCD…`) |
| `created_at` / `last_used_at` / `expires_at` | TEXT | RFC3339, `''`이면 없음 |

**`record_targets`**: Record ↔ Target N:M 연결

| 컬럼 | 타입 | 설명 |
|---|---|---|
| `id` | TEXT PK | UUID |
| `record_id` | TEXT FK → `records.id` | `ON DELETE CASCADE` |
| `target_id` | TEXT FK → `targets.id` | `ON DELETE CASCADE` |
| `created_at` | TEXT | RFC3339 |

제약: `UNIQUE (record_id, target_id)`, 양쪽 FK에 인덱스

### 마이그레이션

마이그레이션 SQL은 `internal/adapter/sqlite/migrations/`에 있고 `go:embed`로 바이너리에 포함됩니다. 애플리케이션이 시작할 때 `sqlite.Open()`이 goose Provider API로 미적용 마이그레이션을 자동 실행합니다(전역 상태를 쓰지 않음).

```bash
# goose CLI 설치
go install github.com/pressly/goose/v3/cmd/goose@latest

# 새 마이그레이션 생성
goose -dir internal/adapter/sqlite/migrations create <이름> sql

# 상태 확인
goose -dir internal/adapter/sqlite/migrations sqlite3 ./data/app.db status
```

생성된 파일의 `-- +goose Up` 아래에 적용 SQL, `-- +goose Down` 아래에 롤백 SQL을 작성합니다.

## REST API

모든 API는 `/api/v1` 아래에 있고 JSON을 주고받습니다. `GET /healthz`(서버 상태), `GET /openapi.yaml`(API 명세), `GET /metrics`(Prometheus 메트릭), `POST /api/v1/auth/login`만 인증 없이 열려 있습니다. 인증 방식과 역할은 위 "인증·인가"를 참고하세요.

### OpenAPI 명세

전체 요청·응답 스키마는 [`api/openapi.yaml`](api/openapi.yaml)(OpenAPI 3.1)에 있고, 실행 중인 서버에서도 받을 수 있습니다.

```bash
curl http://localhost:58080/openapi.yaml -o openapi.yaml
# Swagger UI로 보기
docker run --rm -p 8081:8080 -e SWAGGER_JSON=/spec/openapi.yaml -v "$PWD/api:/spec" swaggerapi/swagger-ui
```

명세는 테스트로 실제 API와 맞춰집니다 (`test/adapter/http/openapi_test.go`).

- 등록된 라우트와 명세의 경로·메서드가 한쪽에만 있으면 실패합니다.
- REST API 테스트의 **모든 응답**을 명세와 대조합니다. 문서에 없는 상태 코드, 빠진 필수 필드, 문서에 없는 필드, 타입·enum·uuid·date-time 형식이 어긋나면 실패합니다.

API를 바꾸면 `api/openapi.yaml`도 함께 고쳐야 테스트가 통과합니다.

### 인증

자동화에서는 API 토큰을 씁니다. 웹 UI의 "내 계정"에서 발급하거나, 로그인 세션으로 API를 호출해 발급합니다.

```bash
B=http://localhost:58080/api/v1
# 로그인 (쿠키 저장) → csrf_token으로 토큰 발급
CSRF=$(curl -s -c jar -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"..."}' $B/auth/login | jq -r .csrf_token)
curl -s -b jar -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
  -d '{"name":"ci","expires_in":"2160h"}' $B/auth/tokens | jq -r .secret
# → kdd_… (이때만 볼 수 있음)

export TOKEN=kdd_...
curl -H "Authorization: Bearer $TOKEN" $B/records
```

### 엔드포인트

괄호 안은 필요한 최소 역할입니다. 조회(GET)는 viewer, 변경은 editor입니다.

**인증 · 본인 계정**

| 메서드 | 경로 | 설명 | 성공 |
|---|---|---|---|
| POST | `/auth/login` | 로그인 (인증 없음). 세션 쿠키 설정, `csrf_token` 반환 | 200 |
| POST | `/auth/logout` | 로그아웃 (세션 삭제, 쿠키 만료) | 204 |
| GET | `/auth/me` | 현재 사용자, 인증 방식, (세션이면) `csrf_token` | 200 |
| PUT | `/auth/password` | 본인 비밀번호 변경 `{"current_password","new_password"}`. 다른 세션은 끊김 | 204 |
| GET | `/auth/tokens` | 내 API 토큰 목록 (원문 없음) | 200 |
| POST | `/auth/tokens` | 발급 `{"name","expires_in"}` → `{"token", "secret"}` | 201 |
| DELETE | `/auth/tokens/{id}` | 내 토큰 폐기 (다른 사용자의 토큰은 404) | 204 |

**사용자 (admin)**

| 메서드 | 경로 | 설명 | 성공 |
|---|---|---|---|
| GET | `/users` | 목록 (이름순) | 200 |
| POST | `/users` | 생성 `{"username","password","role"}`. 이름 중복이면 409 | 201 |
| GET | `/users/{id}` | 조회 | 200 |
| PATCH | `/users/{id}` | 보낸 필드만 수정 `{"role","disabled","password"}` | 200 |
| DELETE | `/users/{id}` | 삭제 (세션·토큰도 삭제) | 204 |

**레코드**

| 메서드 | 경로 | 설명 | 성공 |
|---|---|---|---|
| GET | `/records` | 목록 | 200 |
| POST | `/records` | 생성. `targets`를 함께 넘기면 IP 기준으로 타겟을 만들거나 재사용해 연결 | 201 |
| GET | `/records/{id}` | 조회 (연결된 타겟·헬스 포함) | 200 |
| PUT | `/records/{id}` | 이름·타입·값·TTL 수정. **타겟 연결은 유지** (아래 연결 API로 관리) | 200 |
| DELETE | `/records/{id}` | 삭제 | 204 |
| GET | `/records/{id}/targets` | 연결된 타겟 목록 | 200 |
| PUT | `/records/{id}/targets` | 연결 전체 교체 `{"target_ids": [...]}`. 하나라도 규칙 위반이면 아무것도 안 바꿈 | 200 |
| PUT | `/records/{id}/targets/{target_id}` | 연결 (멱등) | 204 |
| DELETE | `/records/{id}/targets/{target_id}` | 연결 해제 (멱등) | 204 |

**타겟 · 헬스체크**

| 메서드 | 경로 | 설명 | 성공 |
|---|---|---|---|
| GET | `/targets` | 목록. `?ip=`로 IP 하나 찾기 (없으면 빈 목록) | 200 |
| POST | `/targets` | 생성. **같은 IP가 있으면 기존 타겟을 200으로 반환**, 새로 만들면 201 | 201 / 200 |
| GET | `/targets/{id}` | 조회 | 200 |
| DELETE | `/targets/{id}` | 삭제 (연결도 함께 삭제) | 204 |
| GET | `/targets/{id}/records` | 이 타겟을 쓰는 레코드 목록 | 200 |
| PUT | `/targets/{id}/health-check` | 헬스체크 명세 지정 (상태는 `unknown`으로 초기화) | 200 |
| DELETE | `/targets/{id}/health-check` | 헬스체크 해제 | 204 |
| POST | `/targets/{id}/health-check/run` | 즉시 검사하고 결과 반환. 명세가 없으면 409. DNS 반영은 다음 주기 | 200 |

**이력**

| 메서드 | 경로 | 설명 |
|---|---|---|
| GET | `/history` | 최신순. `?kind=`, `?subject_id=`, `?actor=`, `?since=`·`?until=`(RFC3339), `?limit=`(기본 100, 최대 1000) |

**DNS 벤더 (`DNS_PROVIDER` 설정 시, 미설정이면 503)**

| 메서드 | 경로 | 설명 | 성공 |
|---|---|---|---|
| GET | `/dns/records` | 벤더 레코드 목록. `?name=`, `?type=` | 200 |
| POST | `/dns/records` | 벤더 레코드 생성 (`name`, `type`, `content`, `ttl`(기본 300), `comment`) | 201 |
| GET | `/dns/records/{id}` | 조회 | 200 |
| PUT | `/dns/records/{id}` | 전체 덮어쓰기 | 200 |
| DELETE | `/dns/records/{id}` | 삭제 | 204 |
| GET | `/dns/status` | 동기화 실행 현황 (마지막 실행·성공 시각, 마지막 오류, 누적 횟수). 아래 "동기화 상태 확인" 참고 | 200 |
| POST | `/dns/sync` | 즉시 동기화. `?dry_run=true`면 계획만 반환. 일부 변경 실패 시 502 + `result`(변경별 `error`) | 200 |

> `/dns/records`로 직접 만든 레코드는 관리 표시가 없으므로 동기화가 지우지 않습니다. 동기화 대상 레코드는 `/records`와 `/targets`로 관리하세요.
> 수동 동기화와 주기 작업은 동시에 실행되지 않도록 직렬화됩니다.

### 요청·응답 형식

- 목록 응답은 `{"items": [...]}`입니다 (비어 있으면 `[]`).
- 오류 응답은 `{"error": "메시지"}`입니다.
- 헬스체크 명세의 `timeout`은 Go duration 문자열입니다 (예: `"500ms"`, `"5s"`).
- 타겟 응답의 `serving`은 DNS에 포함되는지 여부입니다 (`unhealthy`가 아니면 `true`).
- 요청 본문은 최대 1MB입니다.

| 상태 | 언제 |
|---|---|
| 400 | JSON·경로 ID·쿼리 형식 오류, 도메인 규칙 위반 (예: A 레코드에 IPv6, 잘못된 헬스체크 명세) |
| 401 | 인증 없음 (세션·토큰이 없거나 만료·폐기, 비활성 사용자), 로그인 실패 |
| 403 | 역할 권한 부족, 세션 인증 요청의 `X-CSRF-Token` 누락·불일치 |
| 404 | 대상 없음 (레코드·타겟·벤더 레코드·사용자·토큰) |
| 409 | 헬스체크 명세가 없는 타겟 검사, 사용자 이름 중복 |
| 415 | JSON이 아닌 로그인 요청 |
| 429 | 로그인 실패가 너무 많음 |
| 500 | 내부 오류 (내용은 로그에만 남기고 응답에는 노출하지 않음) |
| 502 | DNS 벤더 오류 (벤더 오류 코드·메시지 전달) |
| 503 | DNS 벤더 미설정 |

### 예시

```bash
B=http://localhost:58080/api/v1; H="Authorization: Bearer $TOKEN"

# 레코드 + 타겟 생성 (헬스체크 포함)
curl -H "$H" -X POST $B/records -d '{
  "name": "api.example.com", "type": "A", "ttl": 60,
  "targets": [
    {"ip": "203.0.113.10", "source_kind": "k8s_node", "source_id": "node-a",
     "health_check": {"kind": "http", "port": 15021, "path": "/healthz/ready", "timeout": "2s"}}
  ]
}'

# 타겟을 즉시 검사
curl -H "$H" -X POST $B/targets/<target-id>/health-check/run
# → {"status":"healthy","checked_at":"..."}

# 동기화 계획 확인 후 적용
curl -H "$H" -X POST "$B/dns/sync?dry_run=true"
curl -H "$H" -X POST $B/dns/sync

# 특정 타겟의 상태 변화 이력
curl -H "$H" "$B/history?kind=target.health_changed&subject_id=<target-id>"
```

## 로드맵

- [x] `RecordService` 유스케이스 (검증 후 생성·조회·수정·삭제)
- [x] Target / 연결 관계 유스케이스
- [x] 교체 가능한 헬스체크 (HTTP/HTTPS/TCP/gRPC) 및 주기 실행
- [x] DNS 벤더 포트(`DNSProvider`)와 Cloudflare 레코드 CRUD
- [x] 동기화: `Record.ServingTargets()`를 DNS 벤더 레코드에 반영 (관리 표시 기반, fail-open, dry-run)
- [x] 헬스체크 직후 동기화 (`Reconciler`)
- [x] 이력 관리 (변경·헬스 변화·DNS 동기화 기록, 조회, 보관 기간)
- [x] 다른 DNS 벤더 어댑터 (`adapter/dns/route53`, `google`, `azure`, 공통 `rrset` 계층)
- [x] REST API (레코드·타겟·연결·헬스체크·이력·DNS 레코드·수동 동기화, Bearer 인증)
- [x] OpenAPI 3.1 명세 (테스트로 실제 API와 일치 보장)
- [x] 사용자 인증(세션·API 토큰)과 역할 기반 인가(admin/editor/viewer), 작업자 이력
- [x] 웹 관리 UI (React + Vite, 바이너리에 임베드)
- [x] 동기화 상태 노출 (웹 UI·`GET /dns/status`·Prometheus `/metrics`)
- [ ] OIDC(SSO) 로그인
- [x] 웹 UI 테스트 (Vitest 컴포넌트 테스트 100%, Playwright E2E)
- [x] 테스트 커버리지 100% (`scripts/coverage.sh`)
