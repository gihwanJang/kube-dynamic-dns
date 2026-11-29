package rrset_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"kube-dynamic-dns/internal/adapter/dns/rrset"
	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
	"kube-dynamic-dns/test/testutil"
)

var ctx = context.Background()

// memBackend is a fake Backend that keeps RRSets in memory.
type memBackend struct {
	sets     []rrset.RRSet
	applied  [][]rrset.Change
	listErr  error
	applyErr error
}

func (b *memBackend) List(context.Context) ([]rrset.RRSet, error) {
	if b.listErr != nil {
		return nil, b.listErr
	}
	return slices.Clone(b.sets), nil
}

func (b *memBackend) Apply(_ context.Context, changes []rrset.Change) error {
	if b.applyErr != nil {
		return b.applyErr
	}
	b.applied = append(b.applied, changes)
	for _, c := range changes {
		ref := c.Old
		if ref == nil {
			ref = c.New
		}
		b.sets = slices.DeleteFunc(b.sets, func(s rrset.RRSet) bool { return s.Name == ref.Name && s.Type == ref.Type })
		if c.New != nil {
			b.sets = append(b.sets, *c.New)
		}
	}
	return nil
}

func (b *memBackend) set(name string, typ domain.RecordType) *rrset.RRSet {
	for i := range b.sets {
		if b.sets[i].Name == name && b.sets[i].Type == typ {
			return &b.sets[i]
		}
	}
	return nil
}

func aRecord(name, ip, comment string) domain.ProviderRecord {
	return domain.ProviderRecord{Name: name, Type: domain.RecordTypeA, Content: ip, TTL: 300, Comment: comment}
}

func TestCRUDWithComments(t *testing.T) {
	b := &memBackend{}
	p := rrset.New(b)

	first, err := p.CreateRecord(ctx, aRecord("API.example.com.", "203.0.113.1", "managed-by: kube-dynamic-dns"))
	testutil.NoErr(t, err)
	if first.ID == "" || first.Name != "api.example.com" {
		t.Fatalf("created = %+v", first)
	}
	second, err := p.CreateRecord(ctx, domain.ProviderRecord{Name: "api.example.com", Type: domain.RecordTypeA, Content: "203.0.113.2", TTL: 60})
	testutil.NoErr(t, err)

	// Two values go into one RRSet and the Comment goes into the registry TXT. The TTL follows the last value.
	s := b.set("api.example.com", domain.RecordTypeA)
	if s == nil || s.TTL != 60 || !slices.Equal(s.Values, []string{"203.0.113.1", "203.0.113.2"}) {
		t.Fatalf("rrset = %+v", s)
	}
	reg := b.set("_kdd-a.api.example.com", domain.RecordTypeTXT)
	if reg == nil || reg.TTL != 300 || !slices.Equal(reg.Values, []string{"203.0.113.1 managed-by%3A+kube-dynamic-dns"}) {
		t.Fatalf("registry = %+v", reg)
	}

	// The list hides the registry and attaches a Comment to each value.
	all, err := p.ListRecords(ctx, port.DNSRecordFilter{})
	testutil.NoErr(t, err)
	if len(all) != 2 || all[0].Comment != "managed-by: kube-dynamic-dns" || all[1].Comment != "" || all[0].TTL != 60 {
		t.Fatalf("list = %+v", all)
	}

	got, err := p.GetRecord(ctx, first.ID)
	testutil.NoErr(t, err)
	if got.Content != "203.0.113.1" || got.Comment != "managed-by: kube-dynamic-dns" {
		t.Fatalf("get = %+v", got)
	}

	// Changing the value changes the ID too, and the Comment moves to the new value.
	first.Content = "203.0.113.3"
	updated, err := p.UpdateRecord(ctx, first)
	testutil.NoErr(t, err)
	if updated.ID == first.ID {
		t.Error("id should change with content")
	}
	if _, err := p.GetRecord(ctx, first.ID); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("old id after update: err = %v, want ErrNotFound", err)
	}
	if reg := b.set("_kdd-a.api.example.com", domain.RecordTypeTXT); !slices.Equal(reg.Values, []string{"203.0.113.3 managed-by%3A+kube-dynamic-dns"}) {
		t.Fatalf("registry after update = %+v", reg)
	}

	// Clearing the Comment also deletes the registry RRSet.
	updated.Comment = ""
	updated, err = p.UpdateRecord(ctx, updated)
	testutil.NoErr(t, err)
	if b.set("_kdd-a.api.example.com", domain.RecordTypeTXT) != nil {
		t.Error("empty registry should be deleted")
	}

	testutil.NoErr(t, p.DeleteRecord(ctx, updated.ID))
	testutil.NoErr(t, p.DeleteRecord(ctx, second.ID))
	if len(b.sets) != 0 {
		t.Fatalf("sets after delete = %+v", b.sets)
	}
}

func TestUpdateMovesBetweenSets(t *testing.T) {
	b := &memBackend{}
	p := rrset.New(b)
	rec, err := p.CreateRecord(ctx, aRecord("a.example.com", "203.0.113.1", "note"))
	testutil.NoErr(t, err)

	moved := rec
	moved.Name = "b.example.com"
	moved, err = p.UpdateRecord(ctx, moved)
	testutil.NoErr(t, err)
	if b.set("a.example.com", domain.RecordTypeA) != nil || b.set("_kdd-a.a.example.com", domain.RecordTypeTXT) != nil {
		t.Fatalf("old set should be gone: %+v", b.sets)
	}
	got, err := p.GetRecord(ctx, moved.ID)
	testutil.NoErr(t, err)
	if got.Name != "b.example.com" || got.Comment != "note" {
		t.Fatalf("moved = %+v", got)
	}
	if n := len(b.applied); n != 2 || len(b.applied[1]) != 4 {
		t.Fatalf("applied = %+v", b.applied)
	}
}

func TestUpdateWithoutChangesSkipsBackend(t *testing.T) {
	b := &memBackend{}
	p := rrset.New(b)
	rec, err := p.CreateRecord(ctx, aRecord("a.example.com", "203.0.113.1", "note"))
	testutil.NoErr(t, err)
	_, err = p.UpdateRecord(ctx, rec)
	testutil.NoErr(t, err)
	if len(b.applied) != 1 {
		t.Fatalf("identical update should not call Apply: %+v", b.applied)
	}
}

func TestFilters(t *testing.T) {
	b := &memBackend{sets: []rrset.RRSet{
		{Name: "api.example.com", Type: domain.RecordTypeA, TTL: 300, Values: []string{"203.0.113.1"}},
		{Name: "api.example.com", Type: domain.RecordTypeTXT, TTL: 300, Values: []string{"hello"}},
		{Name: "web.example.com", Type: domain.RecordTypeA, TTL: 300, Values: []string{"203.0.113.2"}},
		{Name: "example.com", Type: "SOA", TTL: 300, Values: []string{"ns. host. 1 2 3 4 5"}}, // unsupported types are hidden
	}}
	p := rrset.New(b)

	all, err := p.ListRecords(ctx, port.DNSRecordFilter{})
	testutil.NoErr(t, err)
	if len(all) != 3 {
		t.Fatalf("all = %+v", all)
	}
	byName, err := p.ListRecords(ctx, port.DNSRecordFilter{Name: "API.example.com."})
	testutil.NoErr(t, err)
	if len(byName) != 2 {
		t.Fatalf("by name = %+v", byName)
	}
	byBoth, err := p.ListRecords(ctx, port.DNSRecordFilter{Name: "api.example.com", Type: domain.RecordTypeA})
	testutil.NoErr(t, err)
	if len(byBoth) != 1 || byBoth[0].Content != "203.0.113.1" {
		t.Fatalf("by name and type = %+v", byBoth)
	}
}

func TestWildcardAndMalformedRegistry(t *testing.T) {
	b := &memBackend{sets: []rrset.RRSet{
		{Name: "*.example.com", Type: domain.RecordTypeA, TTL: 300, Values: []string{"203.0.113.1", "203.0.113.2"}},
		// Malformed entries (no space, invalid % encoding) are ignored.
		{Name: "_kdd-a-wildcard.example.com", Type: domain.RecordTypeTXT, TTL: 300,
			Values: []string{"203.0.113.1 hello", "garbage", "203.0.113.2 %zz", "203.0.113.9 stale"}},
	}}
	p := rrset.New(b)
	all, err := p.ListRecords(ctx, port.DNSRecordFilter{})
	testutil.NoErr(t, err)
	if len(all) != 2 || all[0].Comment != "hello" || all[1].Comment != "" {
		t.Fatalf("list = %+v", all)
	}

	// Rewriting cleans up entries for values that no longer exist and broken entries.
	_, err = p.CreateRecord(ctx, aRecord("*.example.com", "203.0.113.3", "new"))
	testutil.NoErr(t, err)
	reg := b.set("_kdd-a-wildcard.example.com", domain.RecordTypeTXT)
	if !slices.Equal(reg.Values, []string{"203.0.113.1 hello", "203.0.113.3 new"}) {
		t.Fatalf("registry = %+v", reg)
	}
}

func TestErrors(t *testing.T) {
	b := &memBackend{}
	p := rrset.New(b)
	rec, err := p.CreateRecord(ctx, aRecord("a.example.com", "203.0.113.1", ""))
	testutil.NoErr(t, err)
	other, err := p.CreateRecord(ctx, aRecord("a.example.com", "203.0.113.2", ""))
	testutil.NoErr(t, err)

	// Re-creating the same value, or changing a value to one that already exists, yields ErrConflict.
	if _, err := p.CreateRecord(ctx, aRecord("a.example.com", "203.0.113.1", "")); !errors.Is(err, port.ErrConflict) {
		t.Errorf("duplicate create: err = %v", err)
	}
	dup := other
	dup.Content = "203.0.113.1"
	if _, err := p.UpdateRecord(ctx, dup); !errors.Is(err, port.ErrConflict) {
		t.Errorf("duplicate update: err = %v", err)
	}
	// The registry name cannot be used.
	reserved := domain.ProviderRecord{Name: "_kdd-a.a.example.com", Type: domain.RecordTypeTXT, Content: "x", TTL: 300}
	if _, err := p.CreateRecord(ctx, reserved); !errors.Is(err, port.ErrConflict) {
		t.Errorf("reserved name: err = %v", err)
	}

	// An invalid ID or a missing record yields ErrNotFound.
	missing := rec
	missing.ID = "not base64!"
	for _, id := range []string{"not base64!", "bm9uZXdsaW5l" /* "nonewline" */} {
		if _, err := p.GetRecord(ctx, id); !errors.Is(err, port.ErrNotFound) {
			t.Errorf("GetRecord(%q): err = %v", id, err)
		}
		if err := p.DeleteRecord(ctx, id); !errors.Is(err, port.ErrNotFound) {
			t.Errorf("DeleteRecord(%q): err = %v", id, err)
		}
	}
	if _, err := p.UpdateRecord(ctx, missing); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("UpdateRecord(bad id): err = %v", err)
	}
	testutil.NoErr(t, p.DeleteRecord(ctx, rec.ID))
	if _, err := p.UpdateRecord(ctx, rec); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("UpdateRecord(deleted): err = %v", err)
	}
	if err := p.DeleteRecord(ctx, rec.ID); !errors.Is(err, port.ErrNotFound) {
		t.Errorf("DeleteRecord(deleted): err = %v", err)
	}

	// Backend errors are passed through as is.
	b.applyErr = errors.New("apply failed")
	if _, err := p.CreateRecord(ctx, aRecord("b.example.com", "203.0.113.5", "")); err == nil || !strings.Contains(err.Error(), "apply failed") {
		t.Errorf("create with apply error: err = %v", err)
	}
	b.listErr = errors.New("list failed")
	_, err = p.ListRecords(ctx, port.DNSRecordFilter{})
	testutil.MustErr(t, err)
	_, err = p.GetRecord(ctx, other.ID)
	testutil.MustErr(t, err)
	_, err = p.CreateRecord(ctx, aRecord("b.example.com", "203.0.113.5", ""))
	testutil.MustErr(t, err)
	_, err = p.UpdateRecord(ctx, other)
	testutil.MustErr(t, err)
	testutil.MustErr(t, p.DeleteRecord(ctx, other.ID))
}

func TestRData(t *testing.T) {
	long := strings.Repeat("x", 300)
	tests := []struct {
		typ            domain.RecordType
		content, rdata string
	}{
		{domain.RecordTypeA, "203.0.113.1", "203.0.113.1"},
		{domain.RecordTypeCNAME, "target.example.com", "target.example.com."},
		{domain.RecordTypeNS, "ns1.example.com.", "ns1.example.com."},
		{domain.RecordTypeMX, "10 mail.example.com", "10 mail.example.com."},
		{domain.RecordTypeSRV, "1 2 443 svc.example.com", "1 2 443 svc.example.com."},
		{domain.RecordTypePTR, "", ""},
		{domain.RecordTypeTXT, `say "hi" \o/`, `"say \"hi\" \\o/"`},
		{domain.RecordTypeTXT, long, `"` + long[:255] + `" "` + long[255:] + `"`},
	}
	for _, tt := range tests {
		if got := rrset.ToRData(tt.typ, tt.content); got != tt.rdata {
			t.Errorf("ToRData(%s, %q) = %q, want %q", tt.typ, tt.content, got, tt.rdata)
		}
		if got := rrset.FromRData(tt.typ, tt.rdata); got != strings.TrimSuffix(tt.content, ".") {
			t.Errorf("FromRData(%s, %q) = %q, want %q", tt.typ, tt.rdata, got, tt.content)
		}
	}
	// Unquoted TXT is kept as is and \DDD escapes are decoded to bytes. An incomplete trailing escape is ignored.
	for in, want := range map[string]string{
		"plain":          "plain",
		`"a\032b" "c"`:   "a b" + "c",
		`"x\12"`:         "x12",
		`"end\`:          `end\`,
		`"semi\0x1" "y"`: "semi0x1y",
	} {
		if got := rrset.UnquoteTXT(in); got != want {
			t.Errorf("UnquoteTXT(%q) = %q, want %q", in, got, want)
		}
	}
	if got := rrset.SplitTXT(""); !slices.Equal(got, []string{""}) {
		t.Errorf("SplitTXT(\"\") = %q", got)
	}
}
