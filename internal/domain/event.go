package domain

import (
	"time"

	"github.com/google/uuid"
)

// EventKind is the kind of a history event, in "subject.action" form.
type EventKind string

const (
	EventRecordCreated EventKind = "record.created"
	EventRecordUpdated EventKind = "record.updated"
	EventRecordDeleted EventKind = "record.deleted"

	EventTargetCreated      EventKind = "target.created"
	EventTargetDeleted      EventKind = "target.deleted"
	EventHealthCheckChanged EventKind = "target.health_check_changed" // Health check spec changed
	EventHealthChanged      EventKind = "target.health_changed"       // Health status changed (e.g. healthy → unhealthy)

	EventTargetLinked    EventKind = "link.created"
	EventTargetUnlinked  EventKind = "link.removed"
	EventTargetsReplaced EventKind = "link.replaced"

	EventDNSCreated EventKind = "dns.created" // DNS provider record created (by sync)
	EventDNSUpdated EventKind = "dns.updated"
	EventDNSDeleted EventKind = "dns.deleted"

	EventUserCreated     EventKind = "user.created"
	EventUserUpdated     EventKind = "user.updated" // Role, active state, or password reset
	EventUserDeleted     EventKind = "user.deleted"
	EventPasswordChanged EventKind = "user.password_changed" // User changed their own password
	EventLogin           EventKind = "auth.login"
	EventLoginFailed     EventKind = "auth.login_failed"
	EventTokenCreated    EventKind = "token.created"
	EventTokenRevoked    EventKind = "token.revoked"
)

// Event is a single history entry. It records what happened (Kind), to which subject (Subject), and when (OccurredAt).
type Event struct {
	ID         uuid.UUID `json:"id"`
	Kind       EventKind `json:"kind"`
	SubjectID  string    `json:"subject_id"`        // Subject identifier (record/target UUID, provider record ID)
	Subject    string    `json:"subject"`           // Human-readable subject name (record name, IP, etc.)
	Message    string    `json:"message,omitempty"` // What changed
	Error      string    `json:"error,omitempty"`   // Failure reason (failed operation or unhealthy cause)
	Actor      string    `json:"actor,omitempty"`   // Acting user's name ("" = system, e.g. the reconcile loop)
	OccurredAt time.Time `json:"occurred_at"`
}

// NewEvent creates an event at the current time.
func NewEvent(kind EventKind, subjectID, subject, message string) Event {
	return Event{
		ID:         uuid.New(),
		Kind:       kind,
		SubjectID:  subjectID,
		Subject:    subject,
		Message:    message,
		OccurredAt: time.Now().UTC(),
	}
}

// WithError returns the event with the failure reason set if err is non-nil.
func (e Event) WithError(err error) Event {
	if err != nil {
		e.Error = err.Error()
	}
	return e
}
