# 데이터베이스

SQLite 연결 설정, 스키마, 마이그레이션입니다.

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
