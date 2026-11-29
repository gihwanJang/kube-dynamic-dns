// Package rrset은 레코드를 "이름+타입" 묶음(RRSet) 단위로 관리하는 DNS 벤더
// (Route 53, Google Cloud DNS, Azure DNS) 위에 port.DNSProvider를 구현한다.
//
// port.DNSProvider는 값 하나를 레코드 하나로 보고(Cloudflare 방식), 레코드마다 ID와 Comment가 있다.
// RRSet 벤더에는 둘 다 없으므로 이 패키지가 다음과 같이 채운다.
//
//   - ID: 이름·타입·값을 인코딩한 문자열이다. 값이 바뀌면 ID도 바뀐다.
//   - Comment: 같은 존의 레지스트리 TXT 레코드(_kdd-<타입>.<이름>)에 값별로 저장한다.
//     동기화의 관리 표시(app.ManagedMarker)도 여기에 들어간다. 레지스트리 레코드는 목록에 나오지 않는다.
//
// 벤더별 구현은 Backend(RRSet 조회·변경)만 제공하면 된다.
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

// RRSet은 이름과 타입이 같은 레코드 값의 묶음이다.
type RRSet struct {
	Name   string // 소문자 FQDN, 끝의 점 없음 (예: "api.example.com")
	Type   domain.RecordType
	TTL    int
	Values []string // domain.ProviderRecord.Content 형식 (TXT는 따옴표 없는 원문, 도메인은 끝의 점 없음)
}

// Change는 RRSet 하나의 변경이다. Old가 nil이면 생성, New가 nil이면 삭제, 둘 다 있으면 교체이다.
type Change struct {
	Old *RRSet
	New *RRSet
}

// Backend는 벤더의 RRSet 조회·변경 API이다.
type Backend interface {
	// List는 존의 모든 RRSet을 반환한다. 이름은 소문자·끝의 점 없이 정규화해야 한다.
	// 다룰 수 없는 레코드(별칭, 라우팅 정책 등)는 빼도 된다.
	List(ctx context.Context) ([]RRSet, error)
	// Apply는 변경을 적용한다. 가능하면 한 번에(원자적으로) 적용한다.
	Apply(ctx context.Context, changes []Change) error
}

// registryPrefix는 레지스트리 TXT 레코드 이름의 첫 레이블 접두사이다.
const registryPrefix = "_kdd-"

// registryTTL은 레지스트리 TXT 레코드의 TTL(초)이다.
const registryTTL = 300

// Provider는 Backend 위에서 port.DNSProvider를 구현한다.
type Provider struct {
	backend Backend
	// mu는 읽고-고쳐-쓰는 변경이 프로세스 안에서 겹치지 않게 한다.
	mu sync.Mutex
}

var _ port.DNSProvider = (*Provider)(nil)

// New는 Provider를 생성한다.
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

// commit은 변경을 적용하고, 성공하면 record에 새 ID를 붙여 반환한다.
func (p *Provider) commit(ctx context.Context, z *zone, record domain.ProviderRecord) (domain.ProviderRecord, error) {
	if err := p.apply(ctx, z); err != nil {
		return domain.ProviderRecord{}, err
	}
	record.ID = encodeID(valueRef{name: record.Name, typ: record.Type, content: record.Content})
	return record, nil
}

// apply는 바뀐 RRSet이 있을 때만 Backend에 적용한다 (Route 53은 빈 변경을 거부한다).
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

// valueRef는 레코드 값 하나를 가리킨다 (ID를 풀어 쓴 것).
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

// --- 존 상태 (메모리에서 고친 뒤 변경분만 Backend에 적용) ---

type setKey struct {
	name string
	typ  domain.RecordType
}

type zone struct {
	sets    map[setKey]*RRSet
	orig    map[setKey]RRSet
	touched []setKey // 변경한 RRSet (적용 순서)
}

// records는 레지스트리를 뺀 모든 레코드를 이름·타입·값 순으로 반환한다.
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

// add는 값을 추가한다. RRSet의 TTL은 값 전체가 공유하므로 record.TTL로 바뀐다.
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

// remove는 값과 그 Comment를 지운다. 값이 모두 빠진 RRSet은 삭제한다.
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

// changes는 처음 읽은 상태와 비교해 바뀐 RRSet만 반환한다.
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

// --- 레지스트리 (값별 Comment 저장) ---

// registryKey는 RRSet k의 Comment를 담는 TXT 레코드 키이다.
// 와일드카드 이름은 레이블 앞에 붙일 수 없으므로 "_kdd-a-wildcard.<나머지>"를 쓴다.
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

// comments는 RRSet k의 값별 Comment이다 (항상 새 map).
// 항목 형식은 "<값> <Comment>"이며 둘 다 URL 인코딩한다. 형식이 맞지 않는 항목은 무시한다.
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

// putComments는 RRSet k의 Comment를 저장한다. 지금 없는 값의 항목은 버리고, 남는 항목이 없으면 레지스트리를 지운다.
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

// NormalizeName은 이름을 RRSet.Name 형식(소문자, 끝의 점 없음)으로 바꾼다.
func NormalizeName(name string) string {
	return strings.ToLower(strings.TrimSuffix(name, "."))
}
