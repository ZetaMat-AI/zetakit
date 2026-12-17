package gnosys

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/ZetaMat-AI/zetakit/jwt"
)

// Authority replaces both roles and permissions, including when both are empty.
type Authority struct {
	Roles       []string
	Permissions []string
}

// AuthorityProvider loads account-wide grants for unscoped IAM callers.
// A nil result or provider failure falls back to signed claims, as in Java.
// Cancellation and deadlines are never treated as a fallback.
type AuthorityProvider func(context.Context, int64) (*Authority, error)

// Option configures authentication. Later options override earlier settings.
type Option func(*options)

type options struct {
	issuer, audience, keyID, channel string
	leeway                           time.Duration
	keys                             map[string][]byte
	provider                         AuthorityProvider
}

// WithIssuer overrides the expected Java issuer.
func WithIssuer(issuer string) Option { return func(o *options) { o.issuer = issuer } }

// WithAudience checks the receiving service in aud. Without it, aud must be absent.
func WithAudience(audience string) Option { return func(o *options) { o.audience = audience } }

// WithChannel requires a specific signed auth_channel.
func WithChannel(channel string) Option { return func(o *options) { o.channel = channel } }

// WithKeyID sets the primary RS256 key ID.
func WithKeyID(id string) Option { return func(o *options) { o.keyID = id } }

// WithAdditionalPublicKeys adds RS256 verification keys for a rotation window.
func WithAdditionalPublicKeys(keys map[string][]byte) Option {
	return func(o *options) { o.keys = keys }
}

// WithLeeway sets permitted clock skew. Defaults to zero for HMAC and five seconds for RS256.
func WithLeeway(skew time.Duration) Option { return func(o *options) { o.leeway = skew } }

// WithAuthorityProvider enables the optional Java-style IAM lookup.
func WithAuthorityProvider(provider AuthorityProvider) Option {
	return func(o *options) { o.provider = provider }
}

func (o *options) apply(opts []Option) error {
	for _, opt := range opts {
		if opt == nil {
			return errors.New("gnosys: nil option")
		}
		opt(o)
	}
	if strings.TrimSpace(o.channel) != o.channel {
		return errors.New("gnosys: invalid channel")
	}
	return nil
}

func (o options) verification() []jwt.Option {
	return []jwt.Option{jwt.WithIssuer(o.issuer), jwt.WithAudience(o.audience), jwt.WithLeeway(o.leeway)}
}
