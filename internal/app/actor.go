package app

import (
	"context"

	"kube-dynamic-dns/internal/domain"
)

type actorKey struct{}

// WithActor는 요청을 보낸 사용자를 컨텍스트에 담는다. 유스케이스는 이를 이력(Event.Actor)과 권한 확인에 쓴다.
func WithActor(ctx context.Context, user *domain.User) context.Context {
	return context.WithValue(ctx, actorKey{}, user)
}

// ActorFrom은 컨텍스트의 사용자를 반환한다. 없으면(주기 작업 등 시스템 작업) nil이다.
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
