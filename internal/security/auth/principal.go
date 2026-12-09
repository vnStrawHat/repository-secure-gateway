package auth

import (
	"context"

	"rsg/internal/security/authz"
)

// Principal is who a request acts as. Nil means unauthenticated.
type Principal struct {
	UserID    int64
	Username  string
	Anonymous bool
	Privs     []authz.Privilege
}

// Can reports whether p holds perm; a nil principal holds nothing.
func (p *Principal) Can(perm authz.Perm) bool { return p != nil && authz.Allows(p.Privs, perm) }

type ctxKey struct{}

// From returns the request's principal, or nil.
func From(ctx context.Context) *Principal { p, _ := ctx.Value(ctxKey{}).(*Principal); return p }

// WithPrincipal is for tests and internal callers.
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}
