package app_test

import (
	"context"
	"database/sql"
	"errors"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kube-dynamic-dns/internal/adapter/sqlite"
	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"

	"github.com/google/uuid"
)

// fakeChecker is a test implementation of port.HealthChecker.
// It verifies the HealthService flow independently of the actual check method.
type fakeChecker struct {
	fn    func(ctx context.Context, addr netip.Addr, spec domain.HealthCheck) error
	calls atomic.Int32
}

func (f *fakeChecker) Check(ctx context.Context, addr netip.Addr, spec domain.HealthCheck) error {
	f.calls.Add(1)
	return f.fn(ctx, addr, spec)
}

// healthy is a checker that fails on Port 1 and succeeds otherwise.
func portBasedChecker() *fakeChecker {
	return &fakeChecker{fn: func(_ context.Context, _ netip.Addr, spec domain.HealthCheck) error {
		if spec.Port == 1 {
			return errors.New("connection refused")
		}
		return nil
	}}
}

type healthFixture struct {
	db      *sql.DB
	targets port.TargetRepository
	history port.HistoryRepository
}

func newHealthFixture(t *testing.T) healthFixture {
	db := testutil.OpenDB(t)
	return healthFixture{db: db, targets: sqlite.NewTargetRepository(db), history: sqlite.NewHistoryRepository(db)}
}

func (f healthFixture) target(t *testing.T, ip string, spec *domain.HealthCheck) *domain.Target {
	tg := domain.NewTarget(ip, domain.SourceKindExternal, "")
	tg.HealthCheck = spec
	testutil.NoErr(t, f.targets.Create(ctx, tg))
	return tg
}

func (f healthFixture) status(t *testing.T, id uuid.UUID) domain.Health {
	tg, err := f.targets.GetByID(ctx, id)
	testutil.NoErr(t, err)
	return tg.Health
}

func tcp(port int) *domain.HealthCheck {
	return &domain.HealthCheck{Kind: domain.HealthCheckTCP, Port: port}
}

func TestHealthServiceCheckTarget(t *testing.T) {
	f := newHealthFixture(t)
	checker := portBasedChecker()
	svc := app.NewHealthService(f.targets, port.HealthCheckers{domain.HealthCheckTCP: checker}, f.history)

	up := f.target(t, "203.0.113.10", tcp(443))
	h, err := svc.CheckTarget(ctx, up.ID)
	testutil.NoErr(t, err)
	if h.Status != domain.HealthHealthy || h.CheckedAt.IsZero() {
		t.Fatalf("health = %+v", h)
	}
	if got := f.status(t, up.ID); got.Status != domain.HealthHealthy {
		t.Fatalf("stored = %+v", got)
	}

	down := f.target(t, "203.0.113.11", tcp(1))
	h, err = svc.CheckTarget(ctx, down.ID)
	testutil.NoErr(t, err)
	if h.Status != domain.HealthUnhealthy || h.Message != "connection refused" {
		t.Fatalf("health = %+v", h)
	}

	// unregistered method → unhealthy
	grpcTarget := f.target(t, "203.0.113.12", &domain.HealthCheck{Kind: domain.HealthCheckGRPC, Port: 9000})
	h, err = svc.CheckTarget(ctx, grpcTarget.ID)
	testutil.NoErr(t, err)
	if h.Status != domain.HealthUnhealthy {
		t.Fatalf("unregistered kind health = %+v", h)
	}

	noCheck := f.target(t, "203.0.113.13", nil)
	if _, err := svc.CheckTarget(ctx, noCheck.ID); !errors.Is(err, app.ErrNoHealthCheck) {
		t.Errorf("err = %v, want ErrNoHealthCheck", err)
	}
	if _, err := svc.CheckTarget(ctx, uuid.New()); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestHealthServiceAppliesTimeout(t *testing.T) {
	f := newHealthFixture(t)
	var deadline time.Duration
	checker := &fakeChecker{fn: func(ctx context.Context, _ netip.Addr, _ domain.HealthCheck) error {
		d, _ := ctx.Deadline()
		deadline = time.Until(d)
		return nil
	}}
	svc := app.NewHealthService(f.targets, port.HealthCheckers{domain.HealthCheckTCP: checker}, f.history)

	spec := tcp(443)
	spec.Timeout = 300 * time.Millisecond
	tg := f.target(t, "203.0.113.10", spec)
	_, err := svc.CheckTarget(ctx, tg.ID)
	testutil.NoErr(t, err)
	if deadline <= 0 || deadline > 300*time.Millisecond {
		t.Fatalf("deadline = %v, want within 300ms", deadline)
	}
}

func TestHealthServiceInvalidStoredIP(t *testing.T) {
	f := newHealthFixture(t)
	svc := app.NewHealthService(f.targets, port.HealthCheckers{domain.HealthCheckTCP: portBasedChecker()}, f.history)
	tg := f.target(t, "203.0.113.10", tcp(443))
	testutil.Exec(t, f.db, `UPDATE targets SET ip = 'bogus'`)

	h, err := svc.CheckTarget(ctx, tg.ID)
	testutil.NoErr(t, err)
	if h.Status != domain.HealthUnhealthy {
		t.Fatalf("health = %+v, want unhealthy", h)
	}
}

func TestHealthServiceCheckAll(t *testing.T) {
	f := newHealthFixture(t)
	checker := portBasedChecker()
	svc := app.NewHealthService(f.targets, port.HealthCheckers{domain.HealthCheckTCP: checker}, f.history)

	var ups []*domain.Target
	for i := range 20 { // more than the concurrency limit (8)
		ups = append(ups, f.target(t, netip.AddrFrom4([4]byte{203, 0, 113, byte(10 + i)}).String(), tcp(443)))
	}
	down := f.target(t, "198.51.100.1", tcp(1))
	noCheck := f.target(t, "198.51.100.2", nil)

	testutil.NoErr(t, svc.CheckAll(ctx))
	if n := checker.calls.Load(); n != 21 {
		t.Errorf("checker calls = %d, want 21 (targets without check are skipped)", n)
	}
	for _, up := range ups {
		if got := f.status(t, up.ID); got.Status != domain.HealthHealthy {
			t.Fatalf("%s = %+v", up.IP, got)
		}
	}
	if got := f.status(t, down.ID); got.Status != domain.HealthUnhealthy {
		t.Errorf("down = %+v", got)
	}
	if got := f.status(t, noCheck.ID); got.Status != domain.HealthUnknown {
		t.Errorf("noCheck = %+v", got)
	}
}

func TestHealthServiceCheckAllErrors(t *testing.T) {
	t.Run("list fails", func(t *testing.T) {
		f := newHealthFixture(t)
		svc := app.NewHealthService(f.targets, port.HealthCheckers{}, f.history)
		testutil.MustErr(t, svc.CheckAll(testutil.Canceled()))
	})

	t.Run("save fails", func(t *testing.T) {
		f := newHealthFixture(t)
		svc := app.NewHealthService(f.targets, port.HealthCheckers{domain.HealthCheckTCP: portBasedChecker()}, f.history)
		f.target(t, "203.0.113.10", tcp(443))
		testutil.FailOn(t, f.db, "UPDATE", "targets")
		testutil.MustErr(t, svc.CheckAll(ctx))
	})

	t.Run("canceled during check is not saved", func(t *testing.T) {
		f := newHealthFixture(t)
		c, cancel := context.WithCancel(ctx)
		checker := &fakeChecker{fn: func(context.Context, netip.Addr, domain.HealthCheck) error {
			cancel() // shut down mid-check
			return context.Canceled
		}}
		svc := app.NewHealthService(f.targets, port.HealthCheckers{domain.HealthCheckTCP: checker}, f.history)
		tg := f.target(t, "203.0.113.10", tcp(443))

		testutil.NoErr(t, svc.CheckAll(c))
		if got := f.status(t, tg.ID); got.Status != domain.HealthUnknown {
			t.Fatalf("status = %+v, want unchanged unknown", got)
		}
	})
}

// Health state is recorded in history only when it changes, not on every check.
func TestHealthServiceRecordsTransitionsOnly(t *testing.T) {
	f := newHealthFixture(t)
	var fail bool
	checker := &fakeChecker{fn: func(context.Context, netip.Addr, domain.HealthCheck) error {
		if fail {
			return errors.New("connection refused")
		}
		return nil
	}}
	svc := app.NewHealthService(f.targets, port.HealthCheckers{domain.HealthCheckTCP: checker}, f.history)
	tg := f.target(t, "203.0.113.10", tcp(443))

	for _, fails := range []bool{false, false, true, true, false} {
		fail = fails
		testutil.NoErr(t, svc.CheckAll(ctx))
	}

	events, err := f.history.List(ctx, port.HistoryFilter{Kind: domain.EventHealthChanged, SubjectID: tg.ID.String()})
	testutil.NoErr(t, err)
	var got []string
	for i := len(events) - 1; i >= 0; i-- {
		got = append(got, events[i].Message+"|"+events[i].Error)
	}
	want := []string{
		"unknown → healthy|",
		"healthy → unhealthy|connection refused",
		"unhealthy → healthy|",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("transitions =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
