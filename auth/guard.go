// Package auth checks bearer credentials and access policies for Connect and Echo.
package auth

import (
	"context"
	"errors"
	"strings"

	"github.com/ZetaMat-AI/zetakit/apperr"
	"github.com/ZetaMat-AI/zetakit/identity"
)

// Authenticator verifies a bearer token without its scheme and loads current grants.
// Implementations must be safe for concurrent use. Return identity.ErrUnauthenticated
// for invalid credentials. Other verifier failures are treated as unavailable.
type Authenticator interface {
	Authenticate(context.Context, string) (identity.Principal, error)
}

// Rules maps generated procedure names to application policies.
type Rules map[string]identity.Policy

// Guard applies the same policy checks to Connect and Echo. Its zero value
// rejects requests. Use Disabled to explicitly skip checks in development.
type Guard struct {
	verifier Authenticator
	disabled bool
}

var errMissingAuthenticator = errors.New("auth: authenticator is required")

// New builds a guard using the supplied authenticator.
func New(verifier Authenticator) (*Guard, error) {
	if verifier == nil {
		return nil, errMissingAuthenticator
	}
	return &Guard{verifier: verifier}, nil
}

// Disabled preserves anonymous access for local development.
func Disabled() *Guard { return &Guard{disabled: true} }

func (g *Guard) authenticate(ctx context.Context, headers []string) (context.Context, error) {
	if g.verifier == nil {
		return ctx, errMissingAuthenticator
	}
	if err := ctx.Err(); err != nil {
		return ctx, err
	}
	if _, ok := identity.Current(ctx); ok {
		return ctx, nil
	}
	if len(headers) == 0 {
		return ctx, nil
	}
	if len(headers) != 1 {
		return ctx, identity.ErrUnauthenticated
	}
	scheme, token, ok := strings.Cut(headers[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" || strings.ContainsAny(token, " \r\n\t") {
		return ctx, identity.ErrUnauthenticated
	}
	principal, err := g.verifier.Authenticate(ctx, token)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return ctx, err
		}
		if kind, _ := apperr.Classify(err); kind == apperr.Unauthenticated {
			return ctx, identity.ErrUnauthenticated
		}
		return ctx, apperr.New(apperr.Unavailable, "authentication unavailable").Wrap(err)
	}
	if principal.Subject == "" {
		return ctx, identity.ErrUnauthenticated
	}
	return identity.WithPrincipal(ctx, principal), nil
}

type requestHeaders interface {
	Values(string) []string
}

func (g *Guard) authorize(ctx context.Context, headers requestHeaders, policy identity.Policy) (context.Context, error) {
	if g.disabled {
		return ctx, nil
	}
	var bearer []string
	if headers != nil {
		bearer = headers.Values("Authorization")
	}
	ctx, err := g.authenticate(ctx, bearer)
	if err != nil {
		return ctx, err
	}
	p, _ := identity.Current(ctx)
	if !matchesTenant(p.TenantID, headers) {
		return ctx, identity.ErrForbidden
	}
	return ctx, identity.Require(ctx, policy)
}

// A header can only confirm the authenticated tenant, never select a new one.
func matchesTenant(tenant string, headers requestHeaders) bool {
	if tenant == "" || headers == nil {
		return true
	}
	values := headers.Values("X-Tenant-Id")
	switch len(values) {
	case 0:
		return true
	case 1:
		return strings.TrimSpace(values[0]) == "" || values[0] == tenant
	default:
		return false
	}
}
