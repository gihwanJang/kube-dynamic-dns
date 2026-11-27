package domain_test

import (
	"errors"
	"testing"

	"kube-dynamic-dns/internal/domain"
)

func TestNewEvent(t *testing.T) {
	e := domain.NewEvent(domain.EventRecordCreated, "id-1", "api.example.com", "A ttl=300")
	if e.Kind != domain.EventRecordCreated || e.SubjectID != "id-1" || e.Subject != "api.example.com" ||
		e.Message != "A ttl=300" || e.OccurredAt.IsZero() || e.Error != "" {
		t.Fatalf("event = %+v", e)
	}
	if e.WithError(nil).Error != "" {
		t.Error("WithError(nil) must not set error")
	}
	if got := e.WithError(errors.New("boom")).Error; got != "boom" {
		t.Errorf("WithError = %q", got)
	}
}
