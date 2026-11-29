package app_test

import (
	"errors"
	"testing"

	"kube-dynamic-dns/internal/adapter/sqlite"
	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"
)

func TestTargetService(t *testing.T) {
	db := testutil.OpenDB(t)
	svc := app.NewTargetService(sqlite.NewTargetRepository(db), sqlite.NewHistoryRepository(db))

	testutil.MustErr(t, svc.Create(ctx, &domain.Target{IP: "bogus", SourceKind: domain.SourceKindExternal}))

	tg := domain.NewTarget("2001:db8::1", domain.SourceKindExternal, "")
	testutil.NoErr(t, svc.Create(ctx, tg))

	got, err := svc.Get(ctx, tg.ID)
	testutil.NoErr(t, err)
	if got.IP != tg.IP {
		t.Fatalf("Get = %+v", got)
	}
	// Lookups normalize the notation, so a different spelling still matches.
	got, err = svc.GetByIP(ctx, "2001:DB8:0::1")
	testutil.NoErr(t, err)
	if got.ID != tg.ID {
		t.Fatalf("GetByIP = %+v", got)
	}
	if _, err := svc.GetByIP(ctx, "not-an-ip"); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("GetByIP invalid err = %v, want ErrNotFound", err)
	}

	list, err := svc.List(ctx)
	testutil.NoErr(t, err)
	if len(list) != 1 {
		t.Fatalf("List len = %d", len(list))
	}

	testutil.MustErr(t, svc.SetHealthCheck(ctx, tg.ID, &domain.HealthCheck{Kind: "icmp", Port: 1}))
	testutil.NoErr(t, svc.SetHealthCheck(ctx, tg.ID, &domain.HealthCheck{Kind: domain.HealthCheckTCP, Port: 443}))
	got, err = svc.Get(ctx, tg.ID)
	testutil.NoErr(t, err)
	if got.HealthCheck == nil || got.HealthCheck.Port != 443 {
		t.Fatalf("HealthCheck = %+v", got.HealthCheck)
	}
	testutil.NoErr(t, svc.SetHealthCheck(ctx, tg.ID, nil))

	testutil.NoErr(t, svc.Delete(ctx, tg.ID))
	if _, err := svc.Get(ctx, tg.ID); !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("Get after delete err = %v", err)
	}
}
