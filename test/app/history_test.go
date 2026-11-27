package app_test

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"kube-dynamic-dns/internal/adapter/sqlite"
	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"

	"github.com/google/uuid"
)

// historyFixture는 이력을 남기는 서비스 전체를 한 DB 위에 조립한다.
type historyFixture struct {
	db      *sql.DB
	history *app.HistoryService
	records *app.RecordService
	targets *app.TargetService
	links   *app.AssociationService
}

func newHistoryFixture(t *testing.T) historyFixture {
	db := testutil.OpenDB(t)
	recordRepo, targetRepo, historyRepo := sqlite.NewRecordRepository(db), sqlite.NewTargetRepository(db), sqlite.NewHistoryRepository(db)
	return historyFixture{
		db:      db,
		history: app.NewHistoryService(historyRepo),
		records: app.NewRecordService(recordRepo, historyRepo),
		targets: app.NewTargetService(targetRepo, historyRepo),
		links:   app.NewAssociationService(recordRepo, targetRepo, sqlite.NewAssociationRepository(db), historyRepo),
	}
}

// kinds는 이력 종류를 오래된 순으로 반환한다.
func (f historyFixture) kinds(t *testing.T) []domain.EventKind {
	events, err := f.history.List(ctx, port.HistoryFilter{})
	testutil.NoErr(t, err)
	var out []domain.EventKind
	for i := len(events) - 1; i >= 0; i-- {
		out = append(out, events[i].Kind)
	}
	return out
}

func TestHistoryOfManagementOperations(t *testing.T) {
	f := newHistoryFixture(t)

	rec := domain.NewRecord("api.example.com", domain.RecordTypeA, "", 300)
	testutil.NoErr(t, f.records.Create(ctx, rec))
	rec.TTL = 60
	testutil.NoErr(t, f.records.Update(ctx, rec))

	tg := domain.NewTarget("203.0.113.10", domain.SourceKindK8sNode, "node-a")
	testutil.NoErr(t, f.targets.Create(ctx, tg))
	testutil.NoErr(t, f.targets.Create(ctx, domain.NewTarget("203.0.113.10", domain.SourceKindK8sNode, ""))) // 기존 IP 재사용 → 이력 없음
	testutil.NoErr(t, f.targets.SetHealthCheck(ctx, tg.ID, &domain.HealthCheck{Kind: domain.HealthCheckTCP, Port: 443}))
	testutil.NoErr(t, f.targets.SetHealthCheck(ctx, tg.ID, nil))

	testutil.NoErr(t, f.links.Link(ctx, rec.ID, tg.ID))
	testutil.NoErr(t, f.links.ReplaceTargets(ctx, rec.ID, []uuid.UUID{tg.ID}))
	testutil.NoErr(t, f.links.Unlink(ctx, rec.ID, tg.ID))

	testutil.NoErr(t, f.targets.Delete(ctx, tg.ID))
	testutil.NoErr(t, f.records.Delete(ctx, rec.ID))

	want := []domain.EventKind{
		domain.EventRecordCreated, domain.EventRecordUpdated,
		domain.EventTargetCreated, domain.EventHealthCheckChanged, domain.EventHealthCheckChanged,
		domain.EventTargetLinked, domain.EventTargetsReplaced, domain.EventTargetUnlinked,
		domain.EventTargetDeleted, domain.EventRecordDeleted,
	}
	if got := f.kinds(t); !slices.Equal(got, want) {
		t.Fatalf("kinds =\n%v\nwant\n%v", got, want)
	}

	// 대상별 조회와 메시지 내용
	events, err := f.history.List(ctx, port.HistoryFilter{SubjectID: tg.ID.String(), Kind: domain.EventHealthCheckChanged})
	testutil.NoErr(t, err)
	if len(events) != 2 || events[0].Message != "health check disabled" || !strings.Contains(events[1].Message, "tcp port=443") ||
		events[0].Subject != "203.0.113.10" {
		t.Fatalf("health check events = %+v", events)
	}
	deleted, err := f.history.List(ctx, port.HistoryFilter{Kind: domain.EventRecordDeleted})
	testutil.NoErr(t, err)
	if deleted[0].Subject != "api.example.com" || !strings.Contains(deleted[0].Message, "ttl=60") {
		t.Fatalf("record deleted event = %+v", deleted[0])
	}
}

func TestFailedOperationsLeaveNoHistory(t *testing.T) {
	f := newHistoryFixture(t)
	missing := uuid.New()

	rec := domain.NewRecord("api.example.com", domain.RecordTypeA, "", 300)
	testutil.NoErr(t, f.records.Create(ctx, rec))
	tg := domain.NewTarget("203.0.113.10", domain.SourceKindExternal, "")
	testutil.NoErr(t, f.targets.Create(ctx, tg))
	testutil.NoErr(t, f.links.Link(ctx, rec.ID, tg.ID))
	before := len(f.kinds(t))

	// 대상 없음
	if err := f.records.Delete(ctx, missing); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("record delete err = %v", err)
	}
	if err := f.targets.Delete(ctx, missing); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("target delete err = %v", err)
	}
	if err := f.targets.SetHealthCheck(ctx, missing, nil); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("set health check err = %v", err)
	}
	// 저장소 실패
	testutil.MustErr(t, f.records.Create(ctx, rec)) // 중복 ID
	testutil.MustErr(t, f.targets.Create(testutil.Canceled(), domain.NewTarget("203.0.113.99", domain.SourceKindExternal, "")))
	testutil.MustErr(t, f.links.Unlink(testutil.Canceled(), rec.ID, tg.ID))

	testutil.FailOn(t, f.db, "INSERT", "record_targets")
	testutil.FailOn(t, f.db, "UPDATE", "targets")
	testutil.FailOn(t, f.db, "DELETE", "targets")
	testutil.FailOn(t, f.db, "DELETE", "records")
	other := domain.NewTarget("203.0.113.11", domain.SourceKindExternal, "")
	testutil.NoErr(t, f.targets.Create(ctx, other))
	before++ // target.created
	testutil.MustErr(t, f.links.Link(ctx, rec.ID, other.ID))
	testutil.MustErr(t, f.links.ReplaceTargets(ctx, rec.ID, []uuid.UUID{other.ID}))
	testutil.MustErr(t, f.targets.SetHealthCheck(ctx, tg.ID, nil))
	testutil.MustErr(t, f.targets.Delete(ctx, tg.ID))
	testutil.MustErr(t, f.records.Delete(ctx, rec.ID))

	if got := len(f.kinds(t)); got != before {
		t.Fatalf("history grew from %d to %d on failed operations: %v", before, got, f.kinds(t))
	}
}

func TestHistoryFailureDoesNotFailOperation(t *testing.T) {
	f := newHistoryFixture(t)
	testutil.FailOn(t, f.db, "INSERT", "events")

	rec := domain.NewRecord("api.example.com", domain.RecordTypeA, "", 300)
	testutil.NoErr(t, f.records.Create(ctx, rec)) // 이력 저장은 실패하지만 작업은 성공
	if _, err := f.records.Get(ctx, rec.ID); err != nil {
		t.Fatalf("record not stored: %v", err)
	}
}

func TestHistoryServiceListLimit(t *testing.T) {
	db := testutil.OpenDB(t)
	repo := sqlite.NewHistoryRepository(db)
	svc := app.NewHistoryService(repo)

	events := make([]domain.Event, app.MaxHistoryLimit+1)
	for i := range events {
		events[i] = domain.NewEvent(domain.EventRecordCreated, uuid.NewString(), "", "")
	}
	testutil.NoErr(t, repo.Append(ctx, events...))

	for _, tc := range []struct{ limit, want int }{
		{0, app.DefaultHistoryLimit},
		{5, 5},
		{app.MaxHistoryLimit + 500, app.MaxHistoryLimit},
	} {
		got, err := svc.List(ctx, port.HistoryFilter{Limit: tc.limit})
		testutil.NoErr(t, err)
		if len(got) != tc.want {
			t.Errorf("limit %d: got %d, want %d", tc.limit, len(got), tc.want)
		}
	}
}

func TestHistoryServicePrune(t *testing.T) {
	db := testutil.OpenDB(t)
	repo := sqlite.NewHistoryRepository(db)
	svc := app.NewHistoryService(repo)

	old := domain.NewEvent(domain.EventRecordCreated, "old", "", "")
	old.OccurredAt = time.Now().Add(-2 * time.Hour)
	testutil.NoErr(t, repo.Append(ctx, old, domain.NewEvent(domain.EventRecordCreated, "new", "", "")))

	n, err := svc.Prune(ctx, time.Hour)
	testutil.NoErr(t, err)
	if n != 1 {
		t.Fatalf("pruned = %d, want 1", n)
	}
}
