# DNS 동기화

헬스체크 결과를 DNS 벤더 레코드에 반영하는 규칙과 상태 확인 방법입니다.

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
