package app

import (
	"context"

	"kube-dynamic-dns/internal/domain"
)

type actorKey struct{}

// WithActor stores the requesting user in the context. Use cases use it for history (Event.Actor) and authorization checks.
func WithActor(ctx context.Context, user *domain.User) context.Context {
	return context.WithValue(ctx, actorKey{}, user)
}

// ActorFrom returns the user in the context, or nil if there is none (system work such as the reconcile loop).
func ActorFrom(ctx context.Context) *domain.User {
	u, _ := ctx.Value(actorKey{}).(*domain.User)
	return u
}

func actorName(ctx context.Context) string {
	if u := ActorFrom(ctx); u != nil {
		return u.Username
	}
	return ""
}
