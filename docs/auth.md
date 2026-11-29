# 인증·인가

사용자·역할, 세션과 API 토큰 인증입니다.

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
