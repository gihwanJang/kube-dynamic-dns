# 로드맵

구현 현황과 남은 작업입니다.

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
