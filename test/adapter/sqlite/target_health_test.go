package sqlite_test

import (
	"errors"
	"testing"
	"time"

	"kube-dynamic-dns/internal/adapter/sqlite"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"

	"github.com/google/uuid"
)

func TestTargetHealthCheckRoundTrip(t *testing.T) {
	repo := sqlite.NewTargetRepository(testutil.OpenDB(t))

	tg := domain.NewTarget("203.0.113.10", domain.SourceKindK8sNode, "node-a")
	tg.HealthCheck = &domain.HealthCheck{
		Kind: domain.HealthCheckHTTPS, Port: 443, Path: "/healthz", Host: "api.example.com",
		ExpectedStatus: 200, InsecureSkipVerify: true, Timeout: 2 * time.Second,
	}
	testutil.NoErr(t, repo.Create(ctx, tg))

	got, err := repo.GetByID(ctx, tg.ID)
	testutil.NoErr(t, err)
	if got.HealthCheck == nil || *got.HealthCheck != *tg.HealthCheck {
		t.Fatalf("HealthCheck = %+v, want %+v", got.HealthCheck, tg.HealthCheck)
	}
	if got.Health.Status != domain.HealthUnknown || !got.Health.CheckedAt.IsZero() {
		t.Fatalf("Health = %+v, want unknown", got.Health)
	}
}

func TestTargetEmptyStatusStoredAsUnknown(t *testing.T) {
	repo := sqlite.NewTargetRepository(testutil.OpenDB(t))
	tg := &domain.Target{ID: uuid.New(), IP: "203.0.113.10", SourceKind: domain.SourceKindExternal, CreatedAt: time.Now()}
	testutil.NoErr(t, repo.Create(ctx, tg))
	if tg.Health.Status != domain.HealthUnknown {
		t.Fatalf("status = %q, want unknown", tg.Health.Status)
	}
}

func TestTargetUpdateHealth(t *testing.T) {
	repo := sqlite.NewTargetRepository(testutil.OpenDB(t))
	tg := domain.NewTarget("203.0.113.10", domain.SourceKindExternal, "")
	testutil.NoErr(t, repo.Create(ctx, tg))

	checkedAt := time.Date(2026, 11, 24, 1, 2, 3, 0, time.UTC)
	testutil.NoErr(t, repo.UpdateHealth(ctx, tg.ID, domain.Health{
		Status: domain.HealthUnhealthy, CheckedAt: checkedAt, Message: "connection refused",
	}))

	got, err := repo.GetByID(ctx, tg.ID)
	testutil.NoErr(t, err)
	if got.Health.Status != domain.HealthUnhealthy || !got.Health.CheckedAt.Equal(checkedAt) || got.Health.Message != "connection refused" {
		t.Fatalf("Health = %+v", got.Health)
	}

	if err := repo.UpdateHealth(ctx, uuid.New(), domain.Health{}); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("UpdateHealth missing err = %v, want ErrNotFound", err)
	}
}

func TestTargetUpdateHealthCheck(t *testing.T) {
	repo := sqlite.NewTargetRepository(testutil.OpenDB(t))
	tg := domain.NewTarget("203.0.113.10", domain.SourceKindExternal, "")
	testutil.NoErr(t, repo.Create(ctx, tg))
	testutil.NoErr(t, repo.UpdateHealth(ctx, tg.ID, domain.Health{Status: domain.HealthHealthy, CheckedAt: time.Now()}))

	spec := &domain.HealthCheck{Kind: domain.HealthCheckGRPC, Port: 9000, Service: "svc"}
	testutil.NoErr(t, repo.UpdateHealthCheck(ctx, tg.ID, spec))
	got, err := repo.GetByID(ctx, tg.ID)
	testutil.NoErr(t, err)
	if got.HealthCheck == nil || *got.HealthCheck != *spec {
		t.Fatalf("HealthCheck = %+v", got.HealthCheck)
	}
	// Changing the spec resets the state.
	if got.Health.Status != domain.HealthUnknown || !got.Health.CheckedAt.IsZero() {
		t.Fatalf("Health = %+v, want reset to unknown", got.Health)
	}

	testutil.NoErr(t, repo.UpdateHealthCheck(ctx, tg.ID, nil))
	got, err = repo.GetByID(ctx, tg.ID)
	testutil.NoErr(t, err)
	if got.HealthCheck != nil {
		t.Fatalf("HealthCheck = %+v, want nil", got.HealthCheck)
	}

	if err := repo.UpdateHealthCheck(ctx, uuid.New(), nil); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("UpdateHealthCheck missing err = %v, want ErrNotFound", err)
	}
}

// Saving the same IP again keeps the existing health check settings.
func TestTargetUpsertKeepsHealthCheck(t *testing.T) {
	repo := sqlite.NewTargetRepository(testutil.OpenDB(t))
	tg := domain.NewTarget("203.0.113.10", domain.SourceKindExternal, "")
	tg.HealthCheck = &domain.HealthCheck{Kind: domain.HealthCheckTCP, Port: 443}
	testutil.NoErr(t, repo.Create(ctx, tg))

	dup := domain.NewTarget("203.0.113.10", domain.SourceKindExternal, "")
	testutil.NoErr(t, repo.Create(ctx, dup))
	if dup.HealthCheck == nil || dup.HealthCheck.Port != 443 {
		t.Fatalf("HealthCheck = %+v, want existing", dup.HealthCheck)
	}
}

func TestTargetCorruptHealthData(t *testing.T) {
	for _, tc := range []struct{ name, column, value string }{
		{"invalid health_check json", "health_check", "{broken"},
		{"invalid health_checked_at", "health_checked_at", "yesterday"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := testutil.OpenDB(t)
			repo := sqlite.NewTargetRepository(db)
			tg := domain.NewTarget("203.0.113.10", domain.SourceKindExternal, "")
			testutil.NoErr(t, repo.Create(ctx, tg))
			testutil.Exec(t, db, `UPDATE targets SET `+tc.column+` = '`+tc.value+`'`)

			_, err := repo.GetByID(ctx, tg.ID)
			testutil.MustErr(t, err)
		})
	}
}
