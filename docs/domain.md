# 도메인 모델과 유스케이스

벤더 중립적인 도메인 엔티티, 저장소 포트, 애플리케이션 유스케이스입니다.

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
| `HealthService` | `CheckTarget`, `CheckAll`, `Run` | 헬스체크 실행·결과 저장. [헬스체크](health-check.md) 참고 |
| `DNSRecordService` | `List`, `Get`, `Create`, `Update`, `Delete` | DNS 벤더 레코드 CRUD. 요청 전 `ProviderRecord.Validate`. 벤더 설정이 없으면 `Services.DNSRecords`는 `nil` |
| `SyncService` | `SyncAll` | 내부 레코드와 헬스체크 결과를 DNS 벤더에 반영. [DNS 동기화](dns-sync.md) 참고. 벤더 설정이 없으면 `nil` |
| `HistoryService` | `List`, `Prune` | 이력 조회(최신순, 기본 100건·최대 1000건)와 보관 기간 정리. [이력 관리](history.md) 참고 |
| `Reconciler` | `RunOnce`, `Run` | 주기 작업: 헬스체크 → 동기화 → 이력 정리를 한 주기에 순서대로 실행 |
| `AuthService` | `Login`, `Logout`, `AuthenticateSession`, `AuthenticateToken`, `ChangePassword`, `CreateToken`, `ListTokens`, `RevokeToken` | 로그인·세션·API 토큰·본인 비밀번호. [인증·인가](auth.md) 참고 |
| `UserService` | `List`, `Get`, `Create`, `Update`, `Delete`, `EnsureAdmin` | 사용자 관리 (admin). 마지막 활성 admin과 자기 자신 보호 |

모든 변경 유스케이스는 **작업이 성공한 뒤에만** 이력을 남깁니다. 요청한 사용자는 컨텍스트(`app.WithActor`)로 전달되어 이력의 `Actor`에 기록됩니다. 이력 저장이 실패해도 본 작업은 성공으로 두고 로그만 남깁니다.

`app.Services`는 이 서비스들을 묶어 어댑터(HTTP 핸들러)에 주입하는 구조체입니다.
