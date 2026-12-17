// Package gnosys adapts gnosys-security-core access and internal tokens to
// ZetaKit's Connect and Echo middleware. Use one verifier per trust boundary.
package gnosys

import (
	"context"
	"errors"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/ZetaMat-AI/zetakit/auth"
	"github.com/ZetaMat-AI/zetakit/identity"
	"github.com/ZetaMat-AI/zetakit/jwt"
)

type claims struct {
	jwt.RegisteredClaims
	Type        string   `json:"type"`
	Channel     string   `json:"auth_channel"`
	Endpoint    string   `json:"auth_endpoint"`
	AccountID   *int64   `json:"aid"`
	PersonaID   *int64   `json:"pid"`
	TenantID    *int64   `json:"tenant"`
	MFAVerified *bool    `json:"mfa_verified"`
	Roles       []string `json:"roles"`
	Scope       []string `json:"scope"`
}

type authenticator struct {
	verifier jwt.Verifier[claims]
	internal bool
	channel  string
	provider AuthorityProvider
}

const (
	internalTokenType               = "internal"
	iamChannel                      = "iam"
	rolePrefix                      = "ROLE_"
	preAuthRole       identity.Code = rolePrefix + "PRE_AUTH"
)

var _ auth.Authenticator = (*authenticator)(nil)

// NewHMAC accepts untyped access tokens signed by JwtUtil with the raw UTF-8 secret.
func NewHMAC(secret []byte, opts ...Option) (auth.Authenticator, error) {
	cfg := options{issuer: "gnosys-cloud"}
	if err := cfg.apply(opts); err != nil {
		return nil, err
	}
	if cfg.keyID != "" || len(cfg.keys) != 0 {
		return nil, errors.New("gnosys: key IDs apply only to internal tokens")
	}
	v, err := jwt.NewHMAC[claims](secret, cfg.verification()...)
	if err != nil {
		return nil, err
	}
	return &authenticator{verifier: v, channel: cfg.channel, provider: cfg.provider}, nil
}

// NewRS256 verifies internal tokens issued by InternalTokenIssuer. The primary
// key must be a PEM-encoded public key. Unknown key IDs are rejected.
func NewRS256(publicKey []byte, opts ...Option) (auth.Authenticator, error) {
	cfg := options{issuer: "gnosys-internal-auth", keyID: "gnosys-internal-v1", leeway: 5 * time.Second}
	if err := cfg.apply(opts); err != nil {
		return nil, err
	}
	if _, exists := cfg.keys[cfg.keyID]; exists {
		return nil, errors.New("gnosys: duplicate primary key ID")
	}
	keys := map[string][]byte{cfg.keyID: publicKey}
	maps.Copy(keys, cfg.keys)
	v, err := jwt.NewRS256KeySet[claims](keys, cfg.verification()...)
	if err != nil {
		return nil, err
	}
	return &authenticator{verifier: v, internal: true, channel: cfg.channel, provider: cfg.provider}, nil
}

func (a *authenticator) Authenticate(ctx context.Context, raw string) (identity.Principal, error) {
	c, err := a.verifier.Verify(ctx, raw)
	if errors.Is(err, jwt.ErrInvalidToken) {
		return identity.Principal{}, identity.ErrUnauthenticated
	}
	if err != nil {
		return identity.Principal{}, err
	}
	if !a.accepts(c) {
		return identity.Principal{}, identity.ErrUnauthenticated
	}
	grants, err := a.grants(ctx, c)
	if err != nil {
		return identity.Principal{}, err
	}
	p := identity.New(c.Subject, grants...).WithAudience(c.Endpoint)
	p.AccountID = idString(c.AccountID)
	p.PersonaID = idString(c.PersonaID)
	p.TenantID = idString(c.TenantID)
	return p, nil
}

func (a *authenticator) accepts(c claims) bool {
	if a.channel != "" && a.channel != c.Channel {
		return false
	}
	if a.internal {
		return c.Type == internalTokenType && strings.TrimSpace(c.Channel) != ""
	}
	return c.Type == ""
}

func idString(value *int64) string {
	if value == nil {
		return ""
	}
	return strconv.FormatInt(*value, 10)
}

func (a *authenticator) grants(ctx context.Context, c claims) ([]identity.Code, error) {
	if c.MFAVerified != nil && !*c.MFAVerified {
		return []identity.Code{preAuthRole}, nil
	}
	roles, permissions := c.Roles, c.Scope
	if a.provider != nil && c.canLookupAccount() {
		result, err := a.provider(ctx, *c.AccountID)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		if err == nil && result != nil {
			roles, permissions = result.Roles, result.Permissions
		}
	}
	return authorityCodes(roles, permissions), nil
}

func authorityCodes(roles, permissions []string) []identity.Code {
	codes := make([]identity.Code, 0, len(roles)+len(permissions))
	for _, role := range roles {
		role = strings.TrimSpace(role)
		if role == "" {
			continue
		}
		if !strings.HasPrefix(role, rolePrefix) {
			role = rolePrefix + role
		}
		codes = append(codes, identity.Code(role))
	}
	for _, scope := range permissions {
		if code := strings.TrimSpace(scope); code != "" {
			codes = append(codes, identity.Code(code))
		}
	}
	return codes
}

// Account-wide queries cannot safely resolve tenant or persona-specific grants.
func (c claims) canLookupAccount() bool {
	if c.AccountID == nil || c.PersonaID != nil || c.TenantID != nil {
		return false
	}
	return strings.TrimSpace(c.Channel) == "" || c.Channel == iamChannel
}
