// Package identity represents verified caller permissions independent of transport.
package identity

import (
	"context"

	"github.com/ZetaMat-AI/zetakit/apperr"
	"github.com/ZetaMat-AI/zetakit/set"
)

// Code identifies one action on one resource. Empty codes never grant access.
type Code string

var (
	ErrUnauthenticated = apperr.New(apperr.Unauthenticated, "authentication required")
	ErrForbidden       = apperr.New(apperr.PermissionDenied, "permission denied")
)

// Principal is an immutable snapshot of a verified subject's grants.
type Principal struct {
	Subject string
	// Audience is the application context verified by the authenticator.
	Audience string
	// AccountID, PersonaID and TenantID are optional verified identifiers.
	// Empty values represent absent claims, never a default tenant.
	AccountID string
	PersonaID string
	TenantID  string
	grants    set.Set[Code]
}

// New copies the verified codes. Grants are exact and case-sensitive.
func New(subject string, codes ...Code) Principal {
	return Principal{Subject: subject, grants: set.New(codes...)}
}

// WithAudience returns a copy bound to one verified application context.
func (p Principal) WithAudience(name string) Principal {
	p.Audience = name
	return p
}

type principalKey struct{}

// WithPrincipal binds a verified identity to the request.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// Current reports whether a verified subject is available.
func Current(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok && p.Subject != ""
}
