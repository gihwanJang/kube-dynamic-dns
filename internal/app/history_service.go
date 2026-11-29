package app

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
)

const (
	// DefaultHistoryLimit is the number of history events returned when Limit is not set.
	DefaultHistoryLimit = 100
	// MaxHistoryLimit is the maximum number of history events returned at once.
	MaxHistoryLimit = 1000
)

// HistoryService provides the use cases for querying history and managing its retention.
// History is recorded by each use case with recordEvents after the operation succeeds.
type HistoryService struct {
	history port.HistoryRepository
}

// NewHistoryService creates a HistoryService.
func NewHistoryService(history port.HistoryRepository) *HistoryService {
	return &HistoryService{history: history}
}

// List returns history events matching the filter, newest first.
// A Limit of 0 or less becomes DefaultHistoryLimit, and a Limit above MaxHistoryLimit is capped to MaxHistoryLimit.
func (s *HistoryService) List(ctx context.Context, filter port.HistoryFilter) ([]domain.Event, error) {
	if filter.Limit <= 0 {
		filter.Limit = DefaultHistoryLimit
	}
	filter.Limit = min(filter.Limit, MaxHistoryLimit)
	return s.history.List(ctx, filter)
}

// Prune deletes history events older than retention and returns the number deleted.
func (s *HistoryService) Prune(ctx context.Context, retention time.Duration) (int64, error) {
	return s.history.DeleteBefore(ctx, time.Now().Add(-retention))
}

// invalid wraps a validation error in domain.ErrInvalid (so adapters can map it to 400, etc.).
func invalid(err error) error {
	return fmt.Errorf("%w: %w", domain.ErrInvalid, err)
}

// recordEvents records history events. If Actor is empty, it is filled from the user in the context.
// History is auxiliary, so a save failure does not fail the main operation; it is only logged.
func recordEvents(ctx context.Context, history port.HistoryRepository, events ...domain.Event) {
	actor := actorName(ctx)
	for i := range events {
		if events[i].Actor == "" {
			events[i].Actor = actor
		}
	}
	if err := history.Append(ctx, events...); err != nil {
		log.Printf("history: %v", err)
	}
}

// describeRecord summarizes a record for history messages. Example: "A ttl=300 targets=[203.0.113.10]"
func describeRecord(r *domain.Record) string {
	ips := make([]string, len(r.Targets))
	for i, t := range r.Targets {
		ips[i] = t.IP
	}
	return fmt.Sprintf("%s ttl=%d value=%q targets=[%s]", r.Type, r.TTL, r.Value, strings.Join(ips, ", "))
}

// describeHealthCheck summarizes a health check spec for history messages.
func describeHealthCheck(h *domain.HealthCheck) string {
	if h == nil {
		return "health check disabled"
	}
	return fmt.Sprintf("%s port=%d path=%q host=%q service=%q tls=%t timeout=%s",
		h.Kind, h.Port, h.Path, h.Host, h.Service, h.TLS, h.EffectiveTimeout())
}
