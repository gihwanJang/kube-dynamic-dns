package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
)

// ManagedMarker는 동기화가 만든(관리하는) 벤더 레코드의 Comment에 넣는 표시이다.
// 동기화는 이 표시가 있는 레코드만 삭제하므로, 사람이 만든 레코드는 지우지 않는다.
const ManagedMarker = "managed-by: kube-dynamic-dns"

// SyncAction은 동기화 변경 종류이다.
type SyncAction string

const (
	SyncCreate SyncAction = "create"
	SyncUpdate SyncAction = "update"
	SyncDelete SyncAction = "delete"
)

// SyncChange는 동기화가 벤더에 적용할(한) 변경 한 건이다.
type SyncChange struct {
	Action SyncAction
	Record domain.ProviderRecord // create는 만들 내용, update는 바꿀 내용(ID 포함), delete는 지울 레코드
	Reason string
	Err    error // 적용 실패 사유 (dry-run이거나 성공이면 nil)
}

// SyncResult는 동기화 한 번의 결과이다.
type SyncResult struct {
	DryRun  bool
	Changes []SyncChange // 적용 순서: create → update → delete
	// Unmanaged는 관리 대상 이름이지만 관리 표시가 없어 건드리지 않은 레코드이다.
	// 원하는 IP에 없는 값을 가리키므로, 사람이 확인해 지우거나 표시를 달아야 한다.
	Unmanaged []domain.ProviderRecord
	// FailOpen은 IP가 모두 unhealthy라 전체 IP를 유지한 레코드 이름(name/type)이다.
	FailOpen []string
}

// SyncOptions는 동기화 동작 옵션이다.
type SyncOptions struct {
	// DryRun이 true면 변경을 계산만 하고 벤더에 적용하지 않는다.
	DryRun bool
}

// SyncService는 내부 Record(A/AAAA)와 헬스체크 결과를 DNS 벤더 레코드에 반영한다.
//
// 규칙:
//   - 레코드의 원하는 IP는 Record.ServingTargets()이다 (unhealthy 제외).
//     IP가 하나라도 있는데 모두 unhealthy면 전부 빼지 않고 전체 IP를 유지한다 (fail-open).
//   - 원하는 IP 중 벤더에 없는 것은 관리 표시를 달아 생성한다.
//   - 원하는 IP와 같은 값의 관리 표시 없는 레코드는 표시를 달아 관리 대상으로 편입한다 (생성 대신).
//   - 관리 표시가 있는데 원하는 IP에 없는 레코드(빠진 IP, 중복, 로컬에서 삭제된 레코드)는 삭제한다.
//   - 관리 표시가 없는 레코드는 삭제하지 않는다 (SyncResult.Unmanaged로 보고).
//   - 관리 레코드의 TTL이 다르면 맞춘다. 단 벤더 자동 TTL(1)인 레코드는 그대로 둔다.
//   - A/AAAA가 아닌 레코드 타입은 동기화하지 않는다.
type SyncService struct {
	records  port.RecordRepository
	provider port.DNSProvider
	history  port.HistoryRepository
	opts     SyncOptions
	// mu는 동기화를 한 번에 하나만 실행한다 (주기 작업과 수동 API 호출이 겹쳐 중복 생성되는 것을 막음).
	mu sync.Mutex
	// statusMu는 status를 보호한다. 동기화가 오래 걸려도 Status()가 기다리지 않도록 mu와 따로 둔다.
	statusMu sync.Mutex
	status   SyncStatus
}

// SyncStatus는 동기화 실행 현황이다. 프로세스 메모리에만 있어 재시작하면 초기화된다.
// SyncAll만 집계하고, 계획만 계산하는 Plan은 넣지 않는다.
type SyncStatus struct {
	// DryRun은 SYNC_DRY_RUN 설정이다 (true면 변경을 적용하지 않는다).
	DryRun bool
	// Runs는 실행 횟수, Failures는 그중 실패한 횟수이다 (벤더 조회 실패 또는 변경 하나 이상 실패).
	Runs     uint64
	Failures uint64
	// ConsecutiveFailures는 마지막 성공 이후 연속으로 실패한 횟수이다.
	ConsecutiveFailures uint64
	// LastRunAt은 마지막 실행, LastSuccessAt은 마지막으로 성공한 실행이 끝난 시각이다 (없으면 zero).
	LastRunAt     time.Time
	LastSuccessAt time.Time
	// LastError는 마지막 실행의 오류이다 (성공이면 빈 문자열).
	LastError string
	// 마지막 실행의 결과 요약.
	LastChanges       int // 계획한 변경 수
	LastFailedChanges int // 그중 적용에 실패한 수
	LastUnmanaged     int
	LastFailOpen      []string
	// ChangesApplied·ChangesFailed는 종류별 누적 변경 수이다 (dry-run은 세지 않는다).
	ChangesApplied map[SyncAction]uint64
	ChangesFailed  map[SyncAction]uint64
}

// SyncActions는 동기화 변경 종류 전체이다 (적용 순서).
var SyncActions = []SyncAction{SyncCreate, SyncUpdate, SyncDelete}

// Status는 동기화 실행 현황의 사본을 반환한다.
func (s *SyncService) Status() SyncStatus {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	out := s.status
	out.DryRun = s.opts.DryRun
	out.LastFailOpen = slices.Clone(s.status.LastFailOpen)
	out.ChangesApplied, out.ChangesFailed = map[SyncAction]uint64{}, map[SyncAction]uint64{}
	for _, a := range SyncActions {
		out.ChangesApplied[a] = s.status.ChangesApplied[a]
		out.ChangesFailed[a] = s.status.ChangesFailed[a]
	}
	return out
}

// record는 SyncAll 한 번의 결과를 현황에 반영한다.
func (s *SyncService) record(result SyncResult, err error) {
	now := time.Now().UTC()
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	st := &s.status
	if st.ChangesApplied == nil {
		st.ChangesApplied, st.ChangesFailed = map[SyncAction]uint64{}, map[SyncAction]uint64{}
	}
	st.Runs++
	st.LastRunAt = now
	st.LastChanges, st.LastFailedChanges = len(result.Changes), 0
	st.LastUnmanaged = len(result.Unmanaged)
	st.LastFailOpen = slices.Clone(result.FailOpen)
	for _, c := range result.Changes {
		switch {
		case c.Err != nil:
			st.LastFailedChanges++
			st.ChangesFailed[c.Action]++
		case !result.DryRun:
			st.ChangesApplied[c.Action]++
		}
	}
	if err != nil {
		st.Failures++
		st.ConsecutiveFailures++
		st.LastError = err.Error()
		return
	}
	st.ConsecutiveFailures = 0
	st.LastSuccessAt = now
	st.LastError = ""
}

// NewSyncService는 SyncService를 생성한다.
func NewSyncService(records port.RecordRepository, provider port.DNSProvider, history port.HistoryRepository, opts SyncOptions) *SyncService {
	return &SyncService{records: records, provider: provider, history: history, opts: opts}
}

// SyncAll은 모든 레코드를 벤더와 맞춘다. 변경 하나가 실패해도 나머지는 계속 적용하며,
// 실패한 변경은 SyncChange.Err에 남고 반환 오류에 모두 합쳐진다.
func (s *SyncService) SyncAll(ctx context.Context) (SyncResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	result, err := s.plan(ctx)
	if err == nil && !s.opts.DryRun {
		result.DryRun = false
		err = s.apply(ctx, result.Changes)
	}
	s.record(result, err)
	return result, err
}

// Plan은 적용하지 않고 필요한 변경만 계산한다 (결과의 DryRun은 항상 true).
func (s *SyncService) Plan(ctx context.Context) (SyncResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.plan(ctx)
}

func (s *SyncService) plan(ctx context.Context) (SyncResult, error) {
	local, err := s.records.List(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	remote, err := s.provider.ListRecords(ctx, port.DNSRecordFilter{})
	if err != nil {
		return SyncResult{}, err
	}
	result := plan(local, remote)
	result.DryRun = true
	return result, nil
}

func (s *SyncService) apply(ctx context.Context, changes []SyncChange) error {
	var errs []error
	for i := range changes {
		c := &changes[i]
		subjectID := c.Record.ID
		switch c.Action {
		case SyncCreate:
			var created domain.ProviderRecord
			created, c.Err = s.provider.CreateRecord(ctx, c.Record)
			subjectID = created.ID
		case SyncUpdate:
			_, c.Err = s.provider.UpdateRecord(ctx, c.Record)
		case SyncDelete:
			c.Err = s.provider.DeleteRecord(ctx, c.Record.ID)
		}
		if c.Err != nil {
			errs = append(errs, c.Err)
		}
		recordEvents(ctx, s.history, domain.NewEvent(syncEventKinds[c.Action], subjectID,
			fmt.Sprintf("%s %s %s", c.Record.Type, c.Record.Name, c.Record.Content), c.Reason).WithError(c.Err))
	}
	return errors.Join(errs...)
}

var syncEventKinds = map[SyncAction]domain.EventKind{
	SyncCreate: domain.EventDNSCreated,
	SyncUpdate: domain.EventDNSUpdated,
	SyncDelete: domain.EventDNSDeleted,
}

func logSyncResult(r SyncResult, err error) {
	prefix := "dns sync"
	if r.DryRun {
		prefix = "dns sync (dry-run)"
	}
	if err != nil {
		log.Printf("%s: %v", prefix, err)
	}
	for _, c := range r.Changes {
		log.Printf("%s: %s %s %s %s (%s)", prefix, c.Action, c.Record.Type, c.Record.Name, c.Record.Content, c.Reason)
	}
	for _, name := range r.FailOpen {
		log.Printf("%s: all targets of %s are unhealthy, keeping all (fail-open)", prefix, name)
	}
	for _, u := range r.Unmanaged {
		log.Printf("%s: unmanaged record %s %s %s (id=%s) is not a desired target, left as is", prefix, u.Type, u.Name, u.Content, u.ID)
	}
}

// --- 계획 (순수 함수) ---

type recordKey struct {
	name string
	typ  domain.RecordType
}

func (k recordKey) String() string { return k.name + "/" + string(k.typ) }

func keyOf(name string, typ domain.RecordType) recordKey {
	return recordKey{name: strings.ToLower(strings.TrimSuffix(name, ".")), typ: typ}
}

type desiredRecord struct {
	ttl     int
	all     []string // 연결된 모든 IP
	serving []string // DNS에 넣을 IP
}

func (d *desiredRecord) ips() (ips []string, failOpen bool) {
	if len(d.serving) == 0 && len(d.all) > 0 {
		return d.all, true
	}
	return d.serving, false
}

// plan은 로컬 레코드와 벤더 레코드를 비교해 필요한 변경을 계산한다.
func plan(local []*domain.Record, remote []domain.ProviderRecord) SyncResult {
	desired := map[recordKey]*desiredRecord{}
	for _, rec := range local {
		if !rec.Type.UsesTargets() {
			continue
		}
		k := keyOf(rec.Name, rec.Type)
		d, ok := desired[k]
		if !ok {
			d = &desiredRecord{ttl: rec.TTL}
			desired[k] = d
		}
		d.ttl = min(d.ttl, rec.TTL) // 같은 이름의 로컬 레코드가 여럿이면 가장 짧은 TTL
		for _, t := range rec.Targets {
			d.all = append(d.all, normalizeIP(t.IP))
			if t.IsServing() {
				d.serving = append(d.serving, normalizeIP(t.IP))
			}
		}
	}

	remoteByKey := map[recordKey][]domain.ProviderRecord{}
	for _, r := range remote {
		k := keyOf(r.Name, r.Type)
		remoteByKey[k] = append(remoteByKey[k], r)
	}

	var result SyncResult
	var creates, updates, deletes []SyncChange

	for _, k := range sortedKeys(desired, remoteByKey) {
		d, wanted := desired[k]
		existing := remoteByKey[k]
		slices.SortFunc(existing, func(a, b domain.ProviderRecord) int { return cmp.Compare(a.ID, b.ID) })

		if !wanted {
			// 로컬에 없는 이름: 관리 표시가 있는 레코드만 정리한다.
			for _, r := range existing {
				if isManaged(r) {
					deletes = append(deletes, SyncChange{Action: SyncDelete, Record: r, Reason: "record removed locally"})
				}
			}
			continue
		}

		ips, failOpen := d.ips()
		if failOpen {
			result.FailOpen = append(result.FailOpen, k.String())
		}
		want := map[string]bool{}
		for _, ip := range ips {
			want[ip] = true
		}

		matched := map[string]bool{}
		for _, r := range existing {
			ip := normalizeIP(r.Content)
			switch {
			case want[ip] && !matched[ip]:
				matched[ip] = true
				if !isManaged(r) {
					r.Comment = withMarker(r.Comment)
					r.TTL = d.ttl
					updates = append(updates, SyncChange{Action: SyncUpdate, Record: r, Reason: "adopt existing record"})
				} else if r.TTL != domain.AutoTTL && r.TTL != d.ttl {
					r.TTL = d.ttl
					updates = append(updates, SyncChange{Action: SyncUpdate, Record: r, Reason: "ttl changed"})
				}
			case isManaged(r):
				reason := "target unhealthy or unlinked"
				if want[ip] {
					reason = "duplicate record"
				}
				deletes = append(deletes, SyncChange{Action: SyncDelete, Record: r, Reason: reason})
			default:
				result.Unmanaged = append(result.Unmanaged, r)
			}
		}

		for _, ip := range uniqueSorted(ips) {
			if !matched[ip] {
				creates = append(creates, SyncChange{
					Action: SyncCreate,
					Record: domain.ProviderRecord{Name: k.name, Type: k.typ, Content: ip, TTL: d.ttl, Comment: ManagedMarker},
					Reason: "target serving",
				})
			}
		}
	}

	// 새 IP를 먼저 넣고 나중에 빼서, 교체 중 레코드가 비는 순간을 줄인다.
	result.Changes = slices.Concat(creates, updates, deletes)
	return result
}

func isManaged(r domain.ProviderRecord) bool {
	return strings.Contains(r.Comment, ManagedMarker)
}

func withMarker(comment string) string {
	if comment == "" {
		return ManagedMarker
	}
	return comment + " | " + ManagedMarker
}

// normalizeIP는 IP 표기를 정규화한다 (벤더가 다른 표기로 돌려줘도 같은 IP로 비교하기 위함).
func normalizeIP(s string) string {
	if addr, err := netip.ParseAddr(s); err == nil {
		return addr.String()
	}
	return s
}

func uniqueSorted(ss []string) []string {
	out := slices.Clone(ss)
	slices.Sort(out)
	return slices.Compact(out)
}

func sortedKeys(a map[recordKey]*desiredRecord, b map[recordKey][]domain.ProviderRecord) []recordKey {
	keys := make([]recordKey, 0, len(a)+len(b))
	for k := range a {
		keys = append(keys, k)
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(x, y recordKey) int { return cmp.Compare(x.String(), y.String()) })
	return keys
}
