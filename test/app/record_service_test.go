package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"kube-dynamic-dns/internal/adapter/sqlite"
	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"
)

var ctx = context.Background()

func newService(t *testing.T) *app.RecordService {
	db := testutil.OpenDB(t)
	return app.NewRecordService(sqlite.NewRecordRepository(db), sqlite.NewHistoryRepository(db))
}

func validRecord() *domain.Record {
	r := domain.NewRecord("api.example.com", domain.RecordTypeA, "", 300)
	r.Targets = []domain.Target{*domain.NewTarget("203.0.113.10", domain.SourceKindK8sNode, "node-a")}
	return r
}

func TestRecordServiceLifecycle(t *testing.T) {
	svc := newService(t)
	rec := validRecord()
	testutil.NoErr(t, svc.Create(ctx, rec))

	got, err := svc.Get(ctx, rec.ID)
	testutil.NoErr(t, err)
	if got.Name != rec.Name || len(got.Targets) != 1 {
		t.Fatalf("Get = %+v", got)
	}

	list, err := svc.List(ctx)
	testutil.NoErr(t, err)
	if len(list) != 1 {
		t.Fatalf("List len = %d", len(list))
	}

	before := rec.UpdatedAt
	time.Sleep(time.Second) // timestamps are stored as RFC3339 (second precision), so wait at least one second
	rec.TTL = 60
	testutil.NoErr(t, svc.Update(ctx, rec))
	if !rec.UpdatedAt.After(before) {
		t.Errorf("UpdatedAt not refreshed: %v -> %v", before, rec.UpdatedAt)
	}
	got, err = svc.Get(ctx, rec.ID)
	testutil.NoErr(t, err)
	if got.TTL != 60 {
		t.Errorf("TTL = %d, want 60", got.TTL)
	}

	testutil.NoErr(t, svc.Delete(ctx, rec.ID))
	if _, err := svc.Get(ctx, rec.ID); !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("Get after delete err = %v, want ErrNotFound", err)
	}
}

func TestRecordServiceRejectsInvalid(t *testing.T) {
	svc := newService(t)
	invalid := validRecord()
	invalid.Type = domain.RecordTypeAAAA // AAAA with an IPv4 target → validation fails

	testutil.MustErr(t, svc.Create(ctx, invalid))
	if list, _ := svc.List(ctx); len(list) != 0 {
		t.Fatal("invalid record must not be stored")
	}
	testutil.MustErr(t, svc.Update(ctx, invalid))
}

func TestRecordServiceUpdateNotFound(t *testing.T) {
	err := newService(t).Update(ctx, validRecord())
	if !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}
