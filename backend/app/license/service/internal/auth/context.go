package auth

import (
	"context"
	"github.com/go-kratos/kratos/v2/errors"
)

type Principal struct {
	ID, Revision uint64
	Session      string
}
type contextKey struct{}

func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, contextKey{}, p)
}
func FromContext(ctx context.Context) (Principal, error) {
	p, ok := ctx.Value(contextKey{}).(Principal)
	if !ok || p.ID == 0 {
		return Principal{}, errors.Unauthorized("UNAUTHENTICATED", "请先登录")
	}
	return p, nil
}
