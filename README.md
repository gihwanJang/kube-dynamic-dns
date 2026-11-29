# kube-dynamic-dns

[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)](go.mod)
[![Coverage](https://img.shields.io/badge/coverage-100%25-brightgreen)](scripts/coverage.sh)
[![OpenAPI](https://img.shields.io/badge/OpenAPI-3.1-6BA539?logo=openapiinitiative&logoColor=white)](api/openapi.yaml)

----

kube-dynamic-dns는 Kubernetes 환경의 Istio Gateway(노드·로드밸런서·외부 서버 IP)를 헬스체크하고, 그 결과에 따라 DNS 벤더의 레코드를 자동으로 갱신하는 서비스입니다.
장애가 난 IP는 DNS에서 빼고, 회복하면 다시 넣습니다.

지원하는 DNS 벤더는 Cloudflare, AWS Route 53, Google Cloud DNS, Azure DNS입니다.
HTTP/HTTPS/TCP/gRPC 헬스체크, 변경 이력, REST API(OpenAPI 명세), 역할 기반 인증, 웹 관리 UI, Prometheus 메트릭을 단일 바이너리(SQLite 내장, CGO 불필요)로 제공합니다.

----

## To start using kube-dynamic-dns

Kubernetes에 배포하는 방법은 [deploy/README.md](deploy/README.md)를 참고하세요.

```bash
kubectl apply -k deploy/k8s
kubectl -n kube-dynamic-dns port-forward svc/kube-dynamic-dns 58080:80
```

- 환경 변수와 DNS 벤더 설정: [docs/configuration.md](docs/configuration.md)
- 벤더별 인증·권한·제약: [docs/dns-providers.md](docs/dns-providers.md)
- REST API: [docs/api.md](docs/api.md) (서버의 `GET /openapi.yaml`로도 제공)

## To start developing kube-dynamic-dns

Go 1.27 이상이 필요합니다. 웹 UI를 빌드하려면 Node.js 20 이상이 필요합니다.

```bash
git clone https://github.com/gihwanJang/kube-dynamic-dns
cd kube-dynamic-dns
go run ./cmd/server          # http://localhost:58080 (admin / dev-admin-password)
```

웹 UI와 서버를 함께 빌드하고 테스트하려면:

```bash
./scripts/build.sh           # 결과: bin/kube-dynamic-dns
./scripts/coverage.sh        # 전체 테스트 + 커버리지 (100% 미만이면 실패)
```

자세한 내용은 [개발 가이드](docs/development.md)를 참고하세요.

## Documentation

설계 문서와 기능 문서는 [docs/](docs/README.md)에 있습니다.

| 문서 | 내용 |
|---|---|
| [아키텍처](docs/architecture.md) | 기술 스택, 헥사고날 구조, 기동 흐름, 디렉터리 구조 |
| [도메인 모델과 유스케이스](docs/domain.md) | Record, Target, ProviderRecord, 저장소 포트, 유스케이스 |
| [헬스체크와 주기 작업](docs/health-check.md) | 검사 방식, 실행 규칙, `Reconciler` |
| [DNS 벤더](docs/dns-providers.md) | Cloudflare, Route 53, Cloud DNS, Azure DNS 어댑터 |
| [DNS 동기화](docs/dns-sync.md) | 안전 규칙, fail-open, dry-run, 상태·메트릭 |
| [이력 관리](docs/history.md) | 이벤트 종류, 조회, 보관 기간 |
| [인증·인가](docs/auth.md) | 사용자와 역할, 세션·API 토큰 |
| [웹 UI](docs/web-ui.md) | 관리 화면 |
| [설정](docs/configuration.md) | 환경 변수 |
| [데이터베이스](docs/database.md) | SQLite 설정, 스키마, 마이그레이션 |
| [REST API](docs/api.md) | 엔드포인트, 요청·응답 형식, 예시 |
| [개발 가이드](docs/development.md) | 로컬 실행, 테스트 |

## Roadmap

구현 현황과 남은 작업은 [docs/roadmap.md](docs/roadmap.md)에 있습니다.
