# 헬스체크와 주기 작업

타겟 헬스체크 방식과, 헬스체크 → DNS 동기화 → 이력 정리를 묶어 실행하는 주기 작업입니다.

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
