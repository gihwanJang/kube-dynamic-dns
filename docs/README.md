# 문서

kube-dynamic-dns의 설계 문서와 기능 문서입니다. 프로젝트 소개와 시작 방법은 [루트 README](../README.md)를 참고하세요.

## 설계

- [아키텍처](architecture.md): 기술 스택, 헥사고날(Ports & Adapters) 구조, 기동 흐름, 디렉터리 구조
- [도메인 모델과 유스케이스](domain.md): Record, Target, ProviderRecord, 저장소 포트, `internal/app` 유스케이스
- [데이터베이스](database.md): SQLite 연결 설정, 스키마, 마이그레이션

## 기능

- [헬스체크와 주기 작업](health-check.md): HTTP/HTTPS/TCP/gRPC 검사, 실행 규칙, 새 검사 방식 추가, `Reconciler`
- [DNS 벤더](dns-providers.md): Cloudflare, AWS Route 53, Google Cloud DNS, Azure DNS
- [DNS 동기화](dns-sync.md): 동기화 규칙, 안전 규칙, 상태 확인과 Prometheus 메트릭
- [이력 관리](history.md): 기록하는 이벤트, 조회, 보관 기간
- [인증·인가](auth.md): 사용자와 역할, 세션과 API 토큰
- [웹 UI](web-ui.md): 관리 화면

## 운영과 개발

- [설정](configuration.md): 환경 변수와 `.env` 파일
- [REST API](api.md): 인증, 엔드포인트, 요청·응답 형식, 예시
- [배포](../deploy/README.md): 컨테이너 이미지, Kubernetes 배포
- [개발 가이드](development.md): 로컬 실행, 테스트
- [로드맵](roadmap.md)
