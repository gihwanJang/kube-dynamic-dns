# REST API

`/api/v1` REST API의 인증, 엔드포인트, 요청·응답 형식입니다.

## REST API

모든 API는 `/api/v1` 아래에 있고 JSON을 주고받습니다. `GET /healthz`(서버 상태), `GET /openapi.yaml`(API 명세), `GET /metrics`(Prometheus 메트릭), `POST /api/v1/auth/login`만 인증 없이 열려 있습니다. 인증 방식과 역할은 [인증·인가](auth.md)를 참고하세요.

### OpenAPI 명세

전체 요청·응답 스키마는 [`api/openapi.yaml`](../api/openapi.yaml)(OpenAPI 3.1)에 있고, 실행 중인 서버에서도 받을 수 있습니다.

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
| GET | `/dns/status` | 동기화 실행 현황 (마지막 실행·성공 시각, 마지막 오류, 누적 횟수). [DNS 동기화](dns-sync.md#동기화-상태-확인) 참고 | 200 |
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
