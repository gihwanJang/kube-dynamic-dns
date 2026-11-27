package domain_test

import (
	"testing"
	"time"

	"kube-dynamic-dns/internal/domain"
)

func TestHealthCheckKindIsValid(t *testing.T) {
	for _, k := range []domain.HealthCheckKind{
		domain.HealthCheckHTTP, domain.HealthCheckHTTPS, domain.HealthCheckTCP, domain.HealthCheckGRPC,
	} {
		if !k.IsValid() {
			t.Errorf("%s should be valid", k)
		}
	}
	if domain.HealthCheckKind("icmp").IsValid() {
		t.Error("icmp should be invalid")
	}
}

func TestHealthCheckValidate(t *testing.T) {
	tests := []struct {
		name    string
		spec    domain.HealthCheck
		wantErr string
	}{
		{"http minimal", domain.HealthCheck{Kind: domain.HealthCheckHTTP, Port: 80}, ""},
		{"https full", domain.HealthCheck{Kind: domain.HealthCheckHTTPS, Port: 443, Path: "/healthz/ready",
			ExpectedStatus: 204, Host: "api.example.com", InsecureSkipVerify: true, Timeout: time.Second}, ""},
		{"tcp", domain.HealthCheck{Kind: domain.HealthCheckTCP, Port: 15021}, ""},
		{"grpc", domain.HealthCheck{Kind: domain.HealthCheckGRPC, Port: 9000, Service: "svc", TLS: true, Host: "h"}, ""},
		{"unknown kind", domain.HealthCheck{Kind: "icmp", Port: 1}, "unsupported health check kind"},
		{"port zero", domain.HealthCheck{Kind: domain.HealthCheckTCP}, "out of range"},
		{"port too big", domain.HealthCheck{Kind: domain.HealthCheckTCP, Port: 70000}, "out of range"},
		{"negative timeout", domain.HealthCheck{Kind: domain.HealthCheckTCP, Port: 1, Timeout: -1}, "negative"},
		{"path on tcp", domain.HealthCheck{Kind: domain.HealthCheckTCP, Port: 1, Path: "/"}, "only for http"},
		{"status on grpc", domain.HealthCheck{Kind: domain.HealthCheckGRPC, Port: 1, ExpectedStatus: 200}, "only for http"},
		{"relative path", domain.HealthCheck{Kind: domain.HealthCheckHTTP, Port: 1, Path: "healthz"}, "must start with /"},
		{"bad status", domain.HealthCheck{Kind: domain.HealthCheckHTTP, Port: 1, ExpectedStatus: 42}, "expected status"},
		{"service on http", domain.HealthCheck{Kind: domain.HealthCheckHTTP, Port: 1, Service: "s"}, "only for grpc"},
		{"tls on tcp", domain.HealthCheck{Kind: domain.HealthCheckTCP, Port: 1, TLS: true}, "only for grpc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkErr(t, tt.spec.Validate(), tt.wantErr)
		})
	}
}

func TestHealthCheckEffectiveTimeout(t *testing.T) {
	if got := (&domain.HealthCheck{}).EffectiveTimeout(); got != domain.DefaultHealthCheckTimeout {
		t.Errorf("default timeout = %v", got)
	}
	if got := (&domain.HealthCheck{Timeout: time.Second}).EffectiveTimeout(); got != time.Second {
		t.Errorf("timeout = %v, want 1s", got)
	}
}

func TestTargetHealth(t *testing.T) {
	tg := domain.NewTarget("203.0.113.10", domain.SourceKindExternal, "")
	if tg.Health.Status != domain.HealthUnknown || !tg.IsServing() {
		t.Fatalf("new target should be unknown and serving: %+v", tg.Health)
	}

	tg.Health.Status = domain.HealthHealthy
	if !tg.IsServing() {
		t.Error("healthy target should serve")
	}
	tg.Health.Status = domain.HealthUnhealthy
	if tg.IsServing() {
		t.Error("unhealthy target should not serve")
	}

	tg.HealthCheck = &domain.HealthCheck{Kind: domain.HealthCheckTCP, Port: 443}
	checkErr(t, tg.Validate(), "")
	tg.HealthCheck.Port = 0
	checkErr(t, tg.Validate(), "out of range")
}

func TestRecordCheckTargetInvalidIP(t *testing.T) {
	r := domain.NewRecord("a", domain.RecordTypeA, "", 300)
	checkErr(t, r.CheckTarget(&domain.Target{IP: "bogus"}), "invalid target ip")
}

func TestRecordServingTargets(t *testing.T) {
	r := domain.NewRecord("a", domain.RecordTypeA, "", 300)
	up := *domain.NewTarget("203.0.113.10", domain.SourceKindExternal, "")
	down := *domain.NewTarget("203.0.113.11", domain.SourceKindExternal, "")
	down.Health.Status = domain.HealthUnhealthy
	r.Targets = []domain.Target{up, down}

	got := r.ServingTargets()
	if len(got) != 1 || got[0].IP != up.IP {
		t.Fatalf("ServingTargets = %+v, want only %s", got, up.IP)
	}
}
