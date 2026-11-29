package http

import (
	"fmt"
	"time"

	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"

	"github.com/google/uuid"
)

const defaultTTL = 300

// healthCheckDTO is the API representation of a health check spec. timeout is a Go duration string (e.g. "5s").
type healthCheckDTO struct {
	Kind               domain.HealthCheckKind `json:"kind"`
	Port               int                    `json:"port"`
	Path               string                 `json:"path,omitempty"`
	ExpectedStatus     int                    `json:"expected_status,omitempty"`
	Host               string                 `json:"host,omitempty"`
	Service            string                 `json:"service,omitempty"`
	TLS                bool                   `json:"tls,omitempty"`
	InsecureSkipVerify bool                   `json:"insecure_skip_verify,omitempty"`
	Timeout            string                 `json:"timeout,omitempty"`
}

func (d *healthCheckDTO) toDomain() (*domain.HealthCheck, error) {
	h := &domain.HealthCheck{
		Kind: d.Kind, Port: d.Port, Path: d.Path, ExpectedStatus: d.ExpectedStatus, Host: d.Host,
		Service: d.Service, TLS: d.TLS, InsecureSkipVerify: d.InsecureSkipVerify,
	}
	if d.Timeout != "" {
		timeout, err := time.ParseDuration(d.Timeout)
		if err != nil {
			return nil, fmt.Errorf("%w: health check timeout: %w", domain.ErrInvalid, err)
		}
		h.Timeout = timeout
	}
	return h, nil
}

func healthCheckFromDomain(h *domain.HealthCheck) *healthCheckDTO {
	if h == nil {
		return nil
	}
	d := &healthCheckDTO{
		Kind: h.Kind, Port: h.Port, Path: h.Path, ExpectedStatus: h.ExpectedStatus, Host: h.Host,
		Service: h.Service, TLS: h.TLS, InsecureSkipVerify: h.InsecureSkipVerify,
	}
	if h.Timeout != 0 {
		d.Timeout = h.Timeout.String()
	}
	return d
}

// targetInput is a target creation request.
type targetInput struct {
	IP          string            `json:"ip"`
	SourceKind  domain.SourceKind `json:"source_kind"` // Defaults to external when empty
	SourceID    string            `json:"source_id"`
	HealthCheck *healthCheckDTO   `json:"health_check"`
}

func (in targetInput) toDomain() (*domain.Target, error) {
	kind := in.SourceKind
	if kind == "" {
		kind = domain.SourceKindExternal
	}
	t := domain.NewTarget(in.IP, kind, in.SourceID)
	if in.HealthCheck != nil {
		spec, err := in.HealthCheck.toDomain()
		if err != nil {
			return nil, err
		}
		t.HealthCheck = spec
	}
	return t, nil
}

// targetDTO is a target response.
type targetDTO struct {
	ID          uuid.UUID         `json:"id"`
	IP          string            `json:"ip"`
	SourceKind  domain.SourceKind `json:"source_kind"`
	SourceID    string            `json:"source_id"`
	CreatedAt   time.Time         `json:"created_at"`
	HealthCheck *healthCheckDTO   `json:"health_check,omitempty"`
	Health      domain.Health     `json:"health"`
	Serving     bool              `json:"serving"` // Whether it is included in DNS (true unless unhealthy)
}

func targetFromDomain(t *domain.Target) targetDTO {
	return targetDTO{
		ID: t.ID, IP: t.IP, SourceKind: t.SourceKind, SourceID: t.SourceID, CreatedAt: t.CreatedAt,
		HealthCheck: healthCheckFromDomain(t.HealthCheck), Health: t.Health, Serving: t.IsServing(),
	}
}

func targetsFromDomain(ts []domain.Target) []targetDTO {
	out := make([]targetDTO, len(ts))
	for i := range ts {
		out[i] = targetFromDomain(&ts[i])
	}
	return out
}

// recordInput is a record create/update request. targets is ignored on update (PUT).
type recordInput struct {
	Name    string            `json:"name"`
	Type    domain.RecordType `json:"type"`
	Value   string            `json:"value"`
	TTL     int               `json:"ttl"` // Defaults to 300 when empty
	Targets []targetInput     `json:"targets"`
}

func (in recordInput) ttl() int {
	if in.TTL == 0 {
		return defaultTTL
	}
	return in.TTL
}

func (in recordInput) toDomain() (*domain.Record, error) {
	r := domain.NewRecord(in.Name, in.Type, in.Value, in.ttl())
	for _, ti := range in.Targets {
		t, err := ti.toDomain()
		if err != nil {
			return nil, err
		}
		r.Targets = append(r.Targets, *t)
	}
	return r, nil
}

// recordDTO is a record response.
type recordDTO struct {
	ID        uuid.UUID         `json:"id"`
	Name      string            `json:"name"`
	Type      domain.RecordType `json:"type"`
	Value     string            `json:"value"`
	TTL       int               `json:"ttl"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
	Targets   []targetDTO       `json:"targets"`
}

func recordFromDomain(r *domain.Record) recordDTO {
	return recordDTO{
		ID: r.ID, Name: r.Name, Type: r.Type, Value: r.Value, TTL: r.TTL,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Targets: targetsFromDomain(r.Targets),
	}
}

// providerRecordInput is a DNS provider record create/update request.
type providerRecordInput struct {
	Name    string            `json:"name"`
	Type    domain.RecordType `json:"type"`
	Content string            `json:"content"`
	TTL     int               `json:"ttl"` // Defaults to 300 when empty
	Comment string            `json:"comment"`
}

func (in providerRecordInput) toDomain(id string) domain.ProviderRecord {
	ttl := in.TTL
	if ttl == 0 {
		ttl = defaultTTL
	}
	return domain.ProviderRecord{ID: id, Name: in.Name, Type: in.Type, Content: in.Content, TTL: ttl, Comment: in.Comment}
}

// syncChangeDTO and syncResultDTO are the sync result response.
type syncChangeDTO struct {
	Action app.SyncAction        `json:"action"`
	Record domain.ProviderRecord `json:"record"`
	Reason string                `json:"reason"`
	Error  string                `json:"error,omitempty"`
}

type syncResultDTO struct {
	DryRun    bool                    `json:"dry_run"`
	Changes   []syncChangeDTO         `json:"changes"`
	Unmanaged []domain.ProviderRecord `json:"unmanaged"`
	FailOpen  []string                `json:"fail_open"`
}

func syncResultFromApp(r app.SyncResult) syncResultDTO {
	out := syncResultDTO{
		DryRun:    r.DryRun,
		Changes:   make([]syncChangeDTO, len(r.Changes)),
		Unmanaged: append([]domain.ProviderRecord{}, r.Unmanaged...),
		FailOpen:  append([]string{}, r.FailOpen...),
	}
	for i, c := range r.Changes {
		out.Changes[i] = syncChangeDTO{Action: c.Action, Record: c.Record, Reason: c.Reason}
		if c.Err != nil {
			out.Changes[i].Error = c.Err.Error()
		}
	}
	return out
}

// syncStatusDTO is the sync run status response. Times that do not exist yet are omitted.
type syncStatusDTO struct {
	DryRun              bool                `json:"dry_run"`
	Runs                uint64              `json:"runs"`
	Failures            uint64              `json:"failures"`
	ConsecutiveFailures uint64              `json:"consecutive_failures"`
	LastRunAt           *time.Time          `json:"last_run_at,omitempty"`
	LastSuccessAt       *time.Time          `json:"last_success_at,omitempty"`
	LastError           string              `json:"last_error,omitempty"`
	LastResult          syncStatusResultDTO `json:"last_result"`
}

// syncStatusResultDTO summarizes the result of the last run.
type syncStatusResultDTO struct {
	Changes       int      `json:"changes"`
	FailedChanges int      `json:"failed_changes"`
	Unmanaged     int      `json:"unmanaged"`
	FailOpen      []string `json:"fail_open"`
}

func syncStatusFromApp(st app.SyncStatus) syncStatusDTO {
	return syncStatusDTO{
		DryRun:              st.DryRun,
		Runs:                st.Runs,
		Failures:            st.Failures,
		ConsecutiveFailures: st.ConsecutiveFailures,
		LastRunAt:           timeOrNil(st.LastRunAt),
		LastSuccessAt:       timeOrNil(st.LastSuccessAt),
		LastError:           st.LastError,
		LastResult: syncStatusResultDTO{
			Changes:       st.LastChanges,
			FailedChanges: st.LastFailedChanges,
			Unmanaged:     st.LastUnmanaged,
			FailOpen:      append([]string{}, st.LastFailOpen...),
		},
	}
}

func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
