// Package domain은 kube-dynamic-dns의 핵심 도메인 모델을 정의한다.
//
// 이 패키지는 특정 DNS 벤더, 저장소, 웹 프레임워크에 의존하지 않는다.
// 다른 계층(port, app, adapter)이 이 패키지에 의존하며, 그 반대 방향의 의존은 없다.
//
// # 엔티티
//
//   - Record: DNS 레코드 (Name, Type, Value, TTL). 하나의 Record는 여러 Target을 가진다.
//   - Target: DNS 레코드가 가리킬 수 있는 단일 공인 IP. IP는 전역에서 유일하며
//     Record에 종속되지 않고 여러 Record에서 공유된다.
//
// Record와 Target은 N:M 관계이며, 연결 관계는 저장소 계층(record_targets)에서 관리한다.
//
// # 헬스체크
//
//   - HealthCheck: Target을 어떻게 검사할지에 대한 명세 (http, https, tcp, grpc)
//   - Health: Target의 최근 검사 상태 (unknown, healthy, unhealthy)
//
// 검사 방식의 실제 구현은 port.HealthChecker 어댑터가 담당한다.
// Target.IsServing은 unhealthy만 제외하며, Record.ServingTargets로 DNS에 넣을 IP를 고른다.
//
// # 사용자와 권한
//
//   - User: 웹 UI·API 사용자. 비밀번호는 해시(PasswordHash)로만 보관한다.
//   - Role: admin > editor > viewer. Role.Allows로 상위 역할이 하위 권한을 포함하는지 판단한다.
//   - Session: 웹 로그인 세션 (토큰 해시, CSRF 토큰, 만료 시각)
//   - APIToken: 사용자가 발급한 API 토큰 (토큰 해시, 만료 시각). 발급한 사용자의 역할로 동작한다.
//
// # 값 타입
//
//   - RecordType: A, AAAA, CNAME, MX, TXT, SRV, NS, PTR
//   - SourceKind: Target IP의 출처 (k8s_node, load_balancer, external)
//   - HealthCheckKind: http, https, tcp, grpc
//   - HealthStatus: unknown, healthy, unhealthy
//
// # 예시
//
// Istio Gateway가 떠 있는 두 K8s 노드를 api.example.com A 레코드로 노출하는 경우:
//
//	rec := domain.NewRecord("api.example.com", domain.RecordTypeA, "", 300)
//	rec.Targets = append(rec.Targets,
//		*domain.NewTarget("203.0.113.10", domain.SourceKindK8sNode, "node-a"),
//		*domain.NewTarget("203.0.113.11", domain.SourceKindK8sNode, "node-b"),
//	)
//	if err := rec.Validate(); err != nil { ... }
package domain
