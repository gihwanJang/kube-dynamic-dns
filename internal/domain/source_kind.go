package domain

// SourceKind is the kind of origin of an IP target.
// It is provider-agnostic: a Kubernetes Node, a LoadBalancer, or a generic external server.
type SourceKind string

const (
	SourceKindK8sNode      SourceKind = "k8s_node"
	SourceKindLoadBalancer SourceKind = "load_balancer"
	SourceKindExternal     SourceKind = "external"
)

// IsValid reports whether the source kind is supported.
func (k SourceKind) IsValid() bool {
	switch k {
	case SourceKindK8sNode, SourceKindLoadBalancer, SourceKindExternal:
		return true
	}
	return false
}
