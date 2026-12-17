// Package jwt verifies signed access tokens without owning application policy or key storage.
package jwt

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"errors"
	"strings"

	jwt "github.com/golang-jwt/jwt/v5"
)

// RegisteredClaims can be used directly or embedded by value in application claims.
type RegisteredClaims = jwt.RegisteredClaims

// ErrInvalidToken covers malformed, expired, incorrectly signed or mismatched tokens.
// It never includes token contents.
var ErrInvalidToken = errors.New("jwt: invalid token")

// Verifier is safe for concurrent use. Verify returns fresh claims on success
// and the zero value of T on failure. It requires exp and a nonblank sub.
type Verifier[T any] interface {
	Verify(ctx context.Context, raw string) (T, error)
}

// Infer the pointer type so callers only specify the claims value type.
type claimsPtr[T any] interface {
	*T
	jwt.Claims
}

type verifier[T any, P claimsPtr[T]] struct {
	parser      *jwt.Parser
	key         jwt.Keyfunc
	hasAudience bool
}

// NewHMAC copies the raw secret and pins one algorithm by key size, matching
// JJWT signWith: 32–47 bytes HS256, 48–63 HS384, 64 or more HS512.
func NewHMAC[T any, P claimsPtr[T]](secret []byte, opts ...Option) (Verifier[T], error) {
	if len(secret) < sha256.Size || len(bytes.TrimSpace(secret)) == 0 {
		return nil, errors.New("jwt: HMAC secret must be at least 32 bytes and cannot be blank")
	}
	method := jwt.SigningMethodHS256
	switch {
	case len(secret) >= sha512.Size:
		method = jwt.SigningMethodHS512
	case len(secret) >= sha512.Size384:
		method = jwt.SigningMethodHS384
	}
	return newVerifier[T, P](method, bytes.Clone(secret), opts)
}

// NewRS256 parses a PEM-encoded RSA public key once. Private keys are not accepted.
func NewRS256[T any, P claimsPtr[T]](publicKeyPEM []byte, opts ...Option) (Verifier[T], error) {
	key, err := parsePublicKey(publicKeyPEM)
	if err != nil {
		return nil, err
	}
	return newVerifier[T, P](jwt.SigningMethodRS256, key, opts)
}

func parsePublicKey(data []byte) (*rsa.PublicKey, error) {
	const minBits = 2048
	key, err := jwt.ParseRSAPublicKeyFromPEM(data)
	if err != nil || key.N.BitLen() < minBits {
		return nil, errors.New("jwt: RS256 requires a PEM RSA public key of at least 2048 bits")
	}
	return key, nil
}

// NewRS256KeySet requires a known kid and pins RS256 for every key. It parses
// the supplied public keys at construction. WithKeyID is for single-key use.
func NewRS256KeySet[T any, P claimsPtr[T]](publicKeys map[string][]byte, opts ...Option) (Verifier[T], error) {
	if len(publicKeys) == 0 {
		return nil, errors.New("jwt: empty public key set")
	}
	keys := make(map[string]*rsa.PublicKey, len(publicKeys))
	for id, data := range publicKeys {
		if id == "" || strings.TrimSpace(id) != id {
			return nil, errors.New("jwt: invalid public key ID")
		}
		key, err := parsePublicKey(data)
		if err != nil {
			return nil, err
		}
		keys[id] = key
	}
	return newVerifier[T, P](jwt.SigningMethodRS256, keys, opts)
}

func newVerifier[T any, P claimsPtr[T]](method jwt.SigningMethod, key any, opts []Option) (Verifier[T], error) {
	var cfg options
	if err := cfg.apply(opts); err != nil {
		return nil, err
	}
	keys, multiple := key.(map[string]*rsa.PublicKey)
	if multiple && cfg.keyID != nil {
		return nil, errors.New("jwt: WithKeyID cannot be combined with a public key set")
	}
	parserOpts := []jwt.ParserOption{
		jwt.WithValidMethods([]string{method.Alg()}),
		jwt.WithIssuer(cfg.issuer),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithStrictDecoding(),
		jwt.WithLeeway(cfg.leeway),
	}
	if cfg.audience != "" {
		parserOpts = append(parserOpts, jwt.WithAudience(cfg.audience))
	}
	return &verifier[T, P]{
		parser:      jwt.NewParser(parserOpts...),
		hasAudience: cfg.audience != "",
		key: func(token *jwt.Token) (any, error) {
			if multiple {
				id, _ := token.Header["kid"].(string)
				if keys[id] == nil {
					return nil, ErrInvalidToken
				}
				return keys[id], nil
			}
			if cfg.keyID != nil && token.Header["kid"] != *cfg.keyID {
				return nil, ErrInvalidToken
			}
			return key, nil
		},
	}, nil
}

func (v *verifier[T, P]) Verify(ctx context.Context, raw string) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	dst := P(new(T))
	token, err := v.parser.ParseWithClaims(raw, dst, v.key)
	if err != nil || !token.Valid {
		return zero, ErrInvalidToken
	}
	subject, err := dst.GetSubject()
	if err != nil || strings.TrimSpace(subject) == "" {
		return zero, ErrInvalidToken
	}
	if !v.hasAudience {
		aud, err := dst.GetAudience()
		if err != nil || len(aud) != 0 {
			return zero, ErrInvalidToken
		}
	}
	return *dst, nil
}
