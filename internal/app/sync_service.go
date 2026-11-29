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

// ManagedMarker is the marker placed in the Comment of provider records that sync created (and manages).
// Sync only deletes records carrying this marker, so records created by people are never deleted.
const ManagedMarker = "managed-by: kube-dynamic-dns"

// SyncAction is the kind of a sync change.
type SyncAction string

const (
	SyncCreate SyncAction = "create"
	SyncUpdate SyncAction = "update"
	SyncDelete SyncAction = "delete"
)

// SyncChange is a single change that sync applies (or applied) to the provider.
type SyncChange struct {
	Action SyncAction
	Record domain.ProviderRecord // create: contents to create; update: new contents (including ID); delete: the record to delete
	Reason string
	Err    error // Reason the apply failed (nil for dry-run or on success)
}

// SyncResult is the result of a single sync run.
type SyncResult struct {
	DryRun  bool
	Changes []SyncChange // Apply order: create → update → delete
	// Unmanaged lists records under a managed name that lack the managed marker and were left untouched.
	// They point to values not in the desired IPs, so a person should review them and delete them or add the marker.
	Unmanaged []domain.ProviderRecord
	// FailOpen lists record names (name/type) whose IPs were all unhealthy, so all IPs were kept.
	FailOpen []string
}

// SyncOptions holds sync behavior options.
type SyncOptions struct {
	// DryRun, when true, only computes changes without applying them to the provider.
	DryRun bool
}

// SyncService applies internal Records (A/AAAA) and health check results to DNS provider records.
//
// Rules:
//   - A record's desired IPs are Record.ServingTargets() (excluding unhealthy ones).
//     If it has IPs but all are unhealthy, all IPs are kept instead of removing them all (fail-open).
//   - Desired IPs missing on the provider are created with the managed marker.
//   - Unmarked records whose value matches a desired IP are adopted by adding the marker (instead of creating new ones).
//   - Marked records not in the desired IPs (removed IPs, duplicates, records deleted locally) are deleted.
//   - Unmarked records are never deleted (they are reported in SyncResult.Unmanaged).
//   - Managed records with a different TTL are updated to match, except records with the provider's automatic TTL (1).
//   - Record types other than A/AAAA are not synced.
type SyncService struct {
	records  port.RecordRepository
	provider port.DNSProvider
	history  port.HistoryRepository
	opts     SyncOptions
	// mu ensures only one sync runs at a time (preventing duplicate creates when the reconcile loop and a manual API call overlap).
	mu sync.Mutex
	// statusMu protects status. It is separate from mu so that Status() does not wait on a long-running sync.
	statusMu sync.Mutex
	status   SyncStatus
}

// SyncStatus is the sync run status. It lives only in process memory and resets on restart.
// Only SyncAll is counted; Plan, which only computes a plan, is not.
type SyncStatus struct {
	// DryRun is the SYNC_DRY_RUN setting (when true, changes are not applied).
	DryRun bool
	// Runs is the number of runs, and Failures is how many of them failed (provider listing failed or at least one change failed).
	Runs     uint64
	Failures uint64
	// ConsecutiveFailures is the number of consecutive failures since the last success.
	ConsecutiveFailures uint64
	// LastRunAt is when the last run finished, and LastSuccessAt is when the last successful run finished (zero if none).
	LastRunAt     time.Time
	LastSuccessAt time.Time
	// LastError is the error of the last run (empty on success).
	LastError string
	// Summary of the last run's result.
	LastChanges       int // Number of planned changes
	LastFailedChanges int // Number of those that failed to apply
	LastUnmanaged     int
	LastFailOpen      []string
	// ChangesApplied and ChangesFailed are cumulative change counts by action (dry-runs are not counted).
	ChangesApplied map[SyncAction]uint64
	ChangesFailed  map[SyncAction]uint64
}

// SyncActions lists all sync actions (in apply order).
var SyncActions = []SyncAction{SyncCreate, SyncUpdate, SyncDelete}

// Status returns a copy of the sync run status.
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

// record folds the result of one SyncAll run into the status.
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

// NewSyncService creates a SyncService.
func NewSyncService(records port.RecordRepository, provider port.DNSProvider, history port.HistoryRepository, opts SyncOptions) *SyncService {
	return &SyncService{records: records, provider: provider, history: history, opts: opts}
}

// SyncAll reconciles all records with the provider. If one change fails, the rest are still applied;
// failed changes are recorded in SyncChange.Err and all are joined into the returned error.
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

// Plan computes the required changes without applying them (DryRun in the result is always true).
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

// --- Planning (pure functions) ---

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
	all     []string // All linked IPs
	serving []string // IPs to put in DNS
}

func (d *desiredRecord) ips() (ips []string, failOpen bool) {
	if len(d.serving) == 0 && len(d.all) > 0 {
		return d.all, true
	}
	return d.serving, false
}

// plan compares local records with provider records and computes the required changes.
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
		d.ttl = min(d.ttl, rec.TTL) // If several local records share a name, use the shortest TTL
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
			// Names not present locally: clean up only records with the managed marker.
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

	// Add new IPs first and remove old ones later to minimize moments when the record is empty during replacement.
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

// normalizeIP normalizes IP notation (so the same IP compares equal even if the provider returns a different notation).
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
