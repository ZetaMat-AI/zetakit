package jwt

import (
	"errors"
	"strings"
	"time"
)

// Option configures a verifier. The last value for each setting wins.
type Option func(*options)

type options struct {
	issuer   string
	audience string
	keyID    *string
	leeway   time.Duration
}

// WithIssuer requires an exact issuer. Every verifier must set it.
func WithIssuer(issuer string) Option {
	return func(o *options) { o.issuer = issuer }
}

// WithAudience requires aud to contain audience. An empty value (the default)
// only accepts tokens without audiences.
func WithAudience(audience string) Option {
	return func(o *options) { o.audience = audience }
}

// WithKeyID pins the kid header to the supplied ID. Omit it for keys without an ID.
func WithKeyID(id string) Option {
	return func(o *options) { o.keyID = &id }
}

// WithLeeway allows clock skew for exp, nbf and iat. The default is zero.
func WithLeeway(skew time.Duration) Option {
	return func(o *options) { o.leeway = skew }
}

func (o *options) apply(opts []Option) error {
	for _, apply := range opts {
		if apply == nil {
			return errors.New("jwt: nil option")
		}
		apply(o)
	}
	if o.issuer == "" {
		return errors.New("jwt: issuer is required")
	}
	if o.issuer != strings.TrimSpace(o.issuer) || o.audience != strings.TrimSpace(o.audience) {
		return errors.New("jwt: issuer and audience must not have surrounding whitespace")
	}
	if o.keyID != nil && (*o.keyID == "" || *o.keyID != strings.TrimSpace(*o.keyID)) {
		return errors.New("jwt: key ID cannot be empty or padded")
	}
	if o.leeway < 0 {
		return errors.New("jwt: leeway cannot be negative")
	}
	return nil
}
