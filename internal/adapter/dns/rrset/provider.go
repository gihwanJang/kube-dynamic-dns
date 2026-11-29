// Package rrset implements port.DNSProvider on top of DNS providers that manage records
// as "name+type" sets (RRSets): Route 53, Google Cloud DNS, and Azure DNS.
//
// port.DNSProvider treats each value as a separate record (the Cloudflare model), and every record has an ID and a Comment.
// RRSet providers have neither, so this package fills them in as follows.
//
//   - ID: a string encoding the name, type, and value. The ID changes when the value changes.
//   - Comment: stored per value in a registry TXT record (_kdd-<type>.<name>) in the same zone.
//     The sync managed marker (app.ManagedMarker) is stored there too. Registry records are not listed.
//
// Each provider implementation only needs to supply a Backend (RRSet reads and changes).
package rrset

import (
	"cmp"
	"context"
	"encoding/base64"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
)

// RRSet is a set of record values sharing the same name and type.
type RRSet struct {
	Name   string // Lowercase FQDN without the trailing dot (e.g. "api.example.com")
	Type   domain.RecordType
	TTL    int
	Values []string // In domain.ProviderRecord.Content format (TXT as unquoted raw text, domains without the trailing dot)
}

// Change is a change to a single RRSet. A nil Old means create, a nil New means delete, and both set means replace.
type Change struct {
	Old *RRSet
	New *RRSet
}

// Backend is a provider's RRSet read and change API.
type Backend interface {
	// List returns all RRSets in the zone. Names must be normalized to lowercase without the trailing dot.
	// Records it cannot handle (aliases, routing policies, etc.) may be omitted.
	List(ctx context.Context) ([]RRSet, error)
	// Apply applies the changes, atomically in a single call when possible.
	Apply(ctx context.Context, changes []Change) error
}

// registryPrefix is the prefix of the first label of registry TXT record names.
const registryPrefix = "_kdd-"

// registryTTL is the TTL (in seconds) of registry TXT records.
const registryTTL = 300

// Provider implements port.DNSProvider on top of a Backend.
type Provider struct {
	backend Backend
	// mu keeps read-modify-write changes from overlapping within the process.
	mu sync.Mutex
}

var _ port.DNSProvider = (*Provider)(nil)

// New creates a Provider.
func New(backend Backend) *Provider {
	return &Provider{backend: backend}
}

func (p *Provider) ListRecords(ctx context.Context, filter port.DNSRecordFilter) ([]domain.ProviderRecord, error) {
	z, err := p.load(ctx)
	if err != nil {
		return nil, err
	}
	name := NormalizeName(filter.Name)
	var out []domain.ProviderRecord
	for _, r := range z.records() {
		if (filter.Name == "" || r.Name == name) && (filter.Type == "" || r.Type == filter.Type) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (p *Provider) GetRecord(ctx context.Context, id string) (domain.ProviderRecord, error) {
	ref, err := decodeID(id)
	if err != nil {
		return domain.ProviderRecord{}, err
	}
	z, err := p.load(ctx)
	if err != nil {
		return domain.ProviderRecord{}, err
	}
	return z.find(ref)
}

func (p *Provider) CreateRecord(ctx context.Context, record domain.ProviderRecord) (domain.ProviderRecord, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	z, err := p.load(ctx)
	if err != nil {
		return domain.ProviderRecord{}, err
	}
	record.Name = NormalizeName(record.Name)
	if err := z.add(record); err != nil {
		return domain.ProviderRecord{}, err
	}
	return p.commit(ctx, z, record)
}

func (p *Provider) UpdateRecord(ctx context.Context, record domain.ProviderRecord) (domain.ProviderRecord, error) {
	ref, err := decodeID(record.ID)
	if err != nil {
		return domain.ProviderRecord{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	z, err := p.load(ctx)
	if err != nil {
		return domain.ProviderRecord{}, err
	}
	if _, err := z.find(ref); err != nil {
		return domain.ProviderRecord{}, err
	}
	z.remove(ref)
	record.Name = NormalizeName(record.Name)
	if err := z.add(record); err != nil {
		return domain.ProviderRecord{}, err
	}
	return p.commit(ctx, z, record)
}

func (p *Provider) DeleteRecord(ctx context.Context, id string) error {
	ref, err := decodeID(id)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	z, err := p.load(ctx)
	if err != nil {
		return err
	}
	if _, err := z.find(ref); err != nil {
		return err
	}
	z.remove(ref)
	return p.apply(ctx, z)
}

// commit applies the changes and, on success, returns record with its new ID.
func (p *Provider) commit(ctx context.Context, z *zone, record domain.ProviderRecord) (domain.ProviderRecord, error) {
	if err := p.apply(ctx, z); err != nil {
		return domain.ProviderRecord{}, err
	}
	record.ID = encodeID(valueRef{name: record.Name, typ: record.Type, content: record.Content})
	return record, nil
}

// apply applies changes to the Backend only when some RRSet changed (Route 53 rejects empty changes).
func (p *Provider) apply(ctx context.Context, z *zone) error {
	changes := z.changes()
	if len(changes) == 0 {
		return nil
	}
	return p.backend.Apply(ctx, changes)
}

func (p *Provider) load(ctx context.Context) (*zone, error) {
	sets, err := p.backend.List(ctx)
	if err != nil {
		return nil, err
	}
	z := &zone{sets: map[setKey]*RRSet{}, orig: map[setKey]RRSet{}}
	for _, s := range sets {
		k := setKey{name: s.Name, typ: s.Type}
		c := clone(s)
		z.sets[k] = &c
		z.orig[k] = clone(s)
	}
	return z, nil
}

// --- ID ---

// valueRef points to a single record value (the decoded form of an ID).
type valueRef struct {
	name    string
	typ     domain.RecordType
	content string
}

func (r valueRef) key() setKey { return setKey{name: r.name, typ: r.typ} }

func encodeID(r valueRef) string {
	return base64.RawURLEncoding.EncodeToString([]byte(r.name + "\n" + string(r.typ) + "\n" + r.content))
}

func decodeID(id string) (valueRef, error) {
	b, err := base64.RawURLEncoding.DecodeString(id)
	parts := strings.SplitN(string(b), "\n", 3)
	if err != nil || len(parts) != 3 {
		return valueRef{}, fmt.Errorf("record %q: %w", id, port.ErrNotFound)
	}
	return valueRef{name: parts[0], typ: domain.RecordType(parts[1]), content: parts[2]}, nil
}

// --- Zone state (modified in memory, then only the diff is applied to the Backend) ---

type setKey struct {
	name string
	typ  domain.RecordType
}

type zone struct {
	sets    map[setKey]*RRSet
	orig    map[setKey]RRSet
	touched []setKey // Changed RRSets (in apply order)
}

// records returns all records except the registry, ordered by name, type, and value.
func (z *zone) records() []domain.ProviderRecord {
	var out []domain.ProviderRecord
	for k, s := range z.sets {
		if !k.typ.IsValid() || isRegistry(k) {
			continue
		}
		comments := z.comments(k)
		for _, v := range s.Values {
			out = append(out, z.record(valueRef{name: k.name, typ: k.typ, content: v}, s.TTL, comments[v]))
		}
	}
	slices.SortFunc(out, func(a, b domain.ProviderRecord) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Type, b.Type), cmp.Compare(a.Content, b.Content))
	})
	return out
}

func (z *zone) record(ref valueRef, ttl int, comment string) domain.ProviderRecord {
	return domain.ProviderRecord{
		ID: encodeID(ref), Name: ref.name, Type: ref.typ, Content: ref.content, TTL: ttl, Comment: comment,
	}
}

func (z *zone) find(ref valueRef) (domain.ProviderRecord, error) {
	k := ref.key()
	if s := z.sets[k]; s != nil && !isRegistry(k) && slices.Contains(s.Values, ref.content) {
		return z.record(ref, s.TTL, z.comments(k)[ref.content]), nil
	}
	return domain.ProviderRecord{}, fmt.Errorf("record %s %s %s: %w", ref.typ, ref.name, ref.content, port.ErrNotFound)
}

// add adds a value. All values in an RRSet share its TTL, so the TTL is set to record.TTL.
func (z *zone) add(record domain.ProviderRecord) error {
	k := setKey{name: record.Name, typ: record.Type}
	if isRegistry(k) {
		return fmt.Errorf("record name %q is reserved for kube-dynamic-dns metadata: %w", record.Name, port.ErrConflict)
	}
	s := z.sets[k]
	if s == nil {
		s = &RRSet{Name: k.name, Type: k.typ}
		z.sets[k] = s
	} else if slices.Contains(s.Values, record.Content) {
		return fmt.Errorf("record %s %s %s: %w", record.Type, record.Name, record.Content, port.ErrConflict)
	}
	comments := z.comments(k)
	s.TTL = record.TTL
	s.Values = append(s.Values, record.Content)
	z.touch(k)
	if record.Comment != "" {
		comments[record.Content] = record.Comment
	}
	z.putComments(k, comments)
	return nil
}

// remove removes a value and its Comment. An RRSet left with no values is deleted.
func (z *zone) remove(ref valueRef) {
	k := ref.key()
	comments := z.comments(k)
	s := z.sets[k]
	s.Values = slices.DeleteFunc(s.Values, func(v string) bool { return v == ref.content })
	if len(s.Values) == 0 {
		delete(z.sets, k)
	}
	z.touch(k)
	z.putComments(k, comments)
}

func (z *zone) touch(k setKey) {
	if !slices.Contains(z.touched, k) {
		z.touched = append(z.touched, k)
	}
}

// changes returns only the RRSets that differ from the state originally read.
func (z *zone) changes() []Change {
	var out []Change
	for _, k := range z.touched {
		o, hadOld := z.orig[k]
		n := z.sets[k]
		switch {
		case !hadOld && n == nil:
			continue
		case hadOld && n != nil && sameSet(o, *n):
			continue
		}
		c := Change{}
		if hadOld {
			c.Old = &o
		}
		if n != nil {
			nn := clone(*n)
			c.New = &nn
		}
		out = append(out, c)
	}
	return out
}

func sameSet(a, b RRSet) bool {
	x, y := slices.Clone(a.Values), slices.Clone(b.Values)
	slices.Sort(x)
	slices.Sort(y)
	return a.TTL == b.TTL && slices.Equal(x, y)
}

func clone(s RRSet) RRSet {
	s.Values = slices.Clone(s.Values)
	return s
}

// --- Registry (per-value Comment storage) ---

// registryKey is the key of the TXT record holding the Comments of RRSet k.
// A wildcard name cannot be prefixed with a label, so "_kdd-a-wildcard.<rest>" is used instead.
func registryKey(k setKey) setKey {
	label := registryPrefix + strings.ToLower(string(k.typ))
	name := label + "." + k.name
	if rest, ok := strings.CutPrefix(k.name, "*."); ok {
		name = label + "-wildcard." + rest
	}
	return setKey{name: name, typ: domain.RecordTypeTXT}
}

func isRegistry(k setKey) bool {
	return k.typ == domain.RecordTypeTXT && strings.HasPrefix(k.name, registryPrefix)
}

// comments returns the per-value Comments of RRSet k (always a new map).
// Each entry has the form "<value> <Comment>", both URL-encoded. Malformed entries are ignored.
func (z *zone) comments(k setKey) map[string]string {
	out := map[string]string{}
	reg := z.sets[registryKey(k)]
	if reg == nil {
		return out
	}
	for _, entry := range reg.Values {
		rawValue, rawComment, ok := strings.Cut(entry, " ")
		value, err1 := url.QueryUnescape(rawValue)
		comment, err2 := url.QueryUnescape(rawComment)
		if ok && err1 == nil && err2 == nil {
			out[value] = comment
		}
	}
	return out
}

// putComments stores the Comments of RRSet k. Entries for values that no longer exist are dropped, and the registry is deleted when no entries remain.
func (z *zone) putComments(k setKey, comments map[string]string) {
	var entries []string
	if s := z.sets[k]; s != nil {
		for _, v := range s.Values {
			if c := comments[v]; c != "" {
				entries = append(entries, url.QueryEscape(v)+" "+url.QueryEscape(c))
			}
		}
	}
	slices.Sort(entries)

	rk := registryKey(k)
	if len(entries) == 0 {
		delete(z.sets, rk)
	} else {
		z.sets[rk] = &RRSet{Name: rk.name, Type: rk.typ, TTL: registryTTL, Values: entries}
	}
	z.touch(rk)
}

// NormalizeName converts a name to the RRSet.Name format (lowercase, no trailing dot).
func NormalizeName(name string) string {
	return strings.ToLower(strings.TrimSuffix(name, "."))
}
