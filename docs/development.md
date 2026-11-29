# 개발 가이드

로컬 실행, 빌드, 테스트 방법입니다.

## 로컬 실행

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
