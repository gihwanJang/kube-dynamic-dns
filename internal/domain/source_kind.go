package domain

// SourceKind은 IP 타겟의 출처 종류를 나타낸다.
// Kubernetes Node, LoadBalancer, 또는 일반 외부 서버 등 벤더에 종속되지 않는다.
type SourceKind string

const (
	SourceKindK8sNode      SourceKind = "k8s_node"
	SourceKindLoadBalancer SourceKind = "load_balancer"
	SourceKindExternal     SourceKind = "external"
)

// IsValid는 지원하는 출처 종류인지 확인한다.
func (k SourceKind) IsValid() bool {
	switch k {
	case SourceKindK8sNode, SourceKindLoadBalancer, SourceKindExternal:
		return true
	}
	return false
}
