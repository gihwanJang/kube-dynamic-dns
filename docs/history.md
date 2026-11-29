# 이력 관리

레코드·타겟 변경, 헬스 상태 변화, DNS 동기화를 기록하는 이력 기능입니다.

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
