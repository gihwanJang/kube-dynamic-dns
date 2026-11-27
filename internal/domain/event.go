package domain

import (
	"time"

	"github.com/google/uuid"
)

// EventKind는 이력 이벤트 종류이다. "대상.동작" 형식이다.
type EventKind string

const (
	EventRecordCreated EventKind = "record.created"
	EventRecordUpdated EventKind = "record.updated"
	EventRecordDeleted EventKind = "record.deleted"

	EventTargetCreated      EventKind = "target.created"
	EventTargetDeleted      EventKind = "target.deleted"
	EventHealthCheckChanged EventKind = "target.health_check_changed" // 헬스체크 명세 변경
	EventHealthChanged      EventKind = "target.health_changed"       // 헬스 상태 변화 (예: healthy → unhealthy)

	EventTargetLinked    EventKind = "link.created"
	EventTargetUnlinked  EventKind = "link.removed"
	EventTargetsReplaced EventKind = "link.replaced"

	EventDNSCreated EventKind = "dns.created" // DNS 벤더 레코드 생성 (동기화)
	EventDNSUpdated EventKind = "dns.updated"
	EventDNSDeleted EventKind = "dns.deleted"

	EventUserCreated     EventKind = "user.created"
	EventUserUpdated     EventKind = "user.updated" // 역할·활성 상태·비밀번호 재설정
	EventUserDeleted     EventKind = "user.deleted"
	EventPasswordChanged EventKind = "user.password_changed" // 본인 비밀번호 변경
	EventLogin           EventKind = "auth.login"
	EventLoginFailed     EventKind = "auth.login_failed"
	EventTokenCreated    EventKind = "token.created"
	EventTokenRevoked    EventKind = "token.revoked"
)

// Event는 이력 한 건이다. 무엇(Kind)이 어떤 대상(Subject)에 언제(OccurredAt) 일어났는지 기록한다.
type Event struct {
	ID         uuid.UUID `json:"id"`
	Kind       EventKind `json:"kind"`
	SubjectID  string    `json:"subject_id"`        // 대상 식별자 (레코드·타겟 UUID, 벤더 레코드 ID)
	Subject    string    `json:"subject"`           // 사람이 읽을 대상 이름 (레코드 이름, IP 등)
	Message    string    `json:"message,omitempty"` // 변경 내용
	Error      string    `json:"error,omitempty"`   // 실패 사유 (실패한 작업·unhealthy 원인)
	Actor      string    `json:"actor,omitempty"`   // 작업한 사용자 이름 ("" = 시스템, 예: 주기 작업)
	OccurredAt time.Time `json:"occurred_at"`
}

// NewEvent는 현재 시각의 이벤트를 만든다.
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

// WithError는 err가 있으면 실패 사유를 담은 이벤트를 반환한다.
func (e Event) WithError(err error) Event {
	if err != nil {
		e.Error = err.Error()
	}
	return e
}
