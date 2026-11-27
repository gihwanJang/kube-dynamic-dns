package sqlite_test

import (
	"testing"
	"time"

	"kube-dynamic-dns/internal/adapter/sqlite"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"
)

func event(kind domain.EventKind, subjectID string, at time.Time) domain.Event {
	e := domain.NewEvent(kind, subjectID, "subject-"+subjectID, "msg")
	e.OccurredAt = at
	return e
}

func TestHistoryAppendAndList(t *testing.T) {
	repo := sqlite.NewHistoryRepository(testutil.OpenDB(t))
	base := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)

	e1 := event(domain.EventRecordCreated, "r1", base)
	e2 := event(domain.EventHealthChanged, "t1", base.Add(time.Second))
	e3 := event(domain.EventHealthChanged, "t1", base.Add(2*time.Second))
	e3.Error = "connection refused"
	// 나노초 차이도 순서가 보존돼야 한다
	e4 := event(domain.EventDNSCreated, "c1", base.Add(2*time.Second+time.Nanosecond))
	testutil.NoErr(t, repo.Append(ctx, e1, e2, e3, e4))

	all, err := repo.List(ctx, port.HistoryFilter{})
	testutil.NoErr(t, err)
	if len(all) != 4 || all[0].ID != e4.ID || all[3].ID != e1.ID {
		t.Fatalf("order = %+v, want newest first", all)
	}
	if all[1].Error != "connection refused" || !all[1].OccurredAt.Equal(e3.OccurredAt) || all[1].Subject != "subject-t1" {
		t.Fatalf("round trip = %+v", all[1])
	}

	for name, tc := range map[string]struct {
		filter port.HistoryFilter
		want   int
	}{
		"kind":    {port.HistoryFilter{Kind: domain.EventHealthChanged}, 2},
		"subject": {port.HistoryFilter{SubjectID: "t1"}, 2},
		"since":   {port.HistoryFilter{Since: base.Add(time.Second)}, 3},
		"until":   {port.HistoryFilter{Until: base.Add(time.Second)}, 1},
		"range":   {port.HistoryFilter{Since: base.Add(time.Second), Until: base.Add(2 * time.Second)}, 1},
		"limit":   {port.HistoryFilter{Limit: 2}, 2},
		"combo":   {port.HistoryFilter{Kind: domain.EventHealthChanged, SubjectID: "t1", Limit: 1}, 1},
	} {
		got, err := repo.List(ctx, tc.filter)
		testutil.NoErr(t, err)
		if len(got) != tc.want {
			t.Errorf("%s: got %d events, want %d", name, len(got), tc.want)
		}
	}
}

func TestHistoryDeleteBefore(t *testing.T) {
	repo := sqlite.NewHistoryRepository(testutil.OpenDB(t))
	now := time.Now()
	testutil.NoErr(t, repo.Append(ctx,
		event(domain.EventRecordCreated, "old1", now.Add(-48*time.Hour)),
		event(domain.EventRecordCreated, "old2", now.Add(-25*time.Hour)),
		event(domain.EventRecordCreated, "new", now),
	))

	n, err := repo.DeleteBefore(ctx, now.Add(-24*time.Hour))
	testutil.NoErr(t, err)
	if n != 2 {
		t.Fatalf("deleted = %d, want 2", n)
	}
	rest, err := repo.List(ctx, port.HistoryFilter{})
	testutil.NoErr(t, err)
	if len(rest) != 1 || rest[0].SubjectID != "new" {
		t.Fatalf("rest = %+v", rest)
	}
}

func TestHistoryErrors(t *testing.T) {
	db := testutil.OpenDB(t)
	repo := sqlite.NewHistoryRepository(db)
	c := testutil.Canceled()

	testutil.MustErr(t, repo.Append(c, event(domain.EventRecordCreated, "x", time.Now())))
	_, err := repo.List(c, port.HistoryFilter{})
	testutil.MustErr(t, err)
	_, err = repo.DeleteBefore(c, time.Now())
	testutil.MustErr(t, err)

	// 같은 ID 두 번 → 한 묶음 전체가 실패한다 (트랜잭션)
	dup := event(domain.EventRecordCreated, "dup", time.Now())
	testutil.MustErr(t, repo.Append(ctx, dup, dup))
	if got, _ := repo.List(ctx, port.HistoryFilter{}); len(got) != 0 {
		t.Fatalf("partial append must be rolled back: %+v", got)
	}

	// 저장된 데이터가 깨진 경우
	testutil.Exec(t, db, `INSERT INTO events (id, kind, occurred_at) VALUES ('bad-uuid', 'k', '2026-01-01T00:00:00.000000000Z')`)
	_, err = repo.List(ctx, port.HistoryFilter{})
	testutil.MustErr(t, err)

	testutil.Exec(t, db, `DELETE FROM events`,
		`INSERT INTO events (id, kind, occurred_at) VALUES ('11111111-1111-1111-1111-111111111111', 'k', 'yesterday')`)
	_, err = repo.List(ctx, port.HistoryFilter{})
	testutil.MustErr(t, err)
}
