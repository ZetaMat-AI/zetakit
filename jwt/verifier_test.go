package jwt_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/ZetaMat-AI/zetakit/jwt"
	sign "github.com/golang-jwt/jwt/v5"
)

type claims struct {
	jwt.RegisteredClaims
	Roles []string `json:"roles"`
}

func sample() sign.MapClaims {
	return sign.MapClaims{
		"iss": "issuer", "sub": "alice", "exp": time.Now().Add(time.Hour).Unix(),
		"roles": []string{"reader"},
	}
}

func signed(t *testing.T, method sign.SigningMethod, key any, kid string, c sign.Claims) string {
	t.Helper()
	token := sign.NewWithClaims(method, c)
	if kid != "" {
		token.Header["kid"] = kid
	}
	raw, err := token.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func reject(t *testing.T, v jwt.Verifier[claims], raw string) {
	t.Helper()
	got, err := v.Verify(t.Context(), raw)
	if !errors.Is(err, jwt.ErrInvalidToken) || !reflect.DeepEqual(got, claims{}) {
		t.Fatal("invalid token must return zero claims and ErrInvalidToken")
	}
}

func TestHMAC(t *testing.T) {
	for _, tc := range []struct {
		size   int
		method sign.SigningMethod
	}{
		{32, sign.SigningMethodHS256}, {47, sign.SigningMethodHS256},
		{48, sign.SigningMethodHS384}, {63, sign.SigningMethodHS384},
		{64, sign.SigningMethodHS512}, {80, sign.SigningMethodHS512},
	} {
		t.Run(tc.method.Alg(), func(t *testing.T) {
			secret := make([]byte, tc.size)
			rand.Read(secret)
			v, err := jwt.NewHMAC[claims](secret, jwt.WithIssuer("issuer"))
			if err != nil {
				t.Fatal(err)
			}
			raw := signed(t, tc.method, secret, "", sample())
			clear(secret)
			got, err := v.Verify(t.Context(), raw)
			if err != nil || got.Subject != "alice" || !reflect.DeepEqual(got.Roles, []string{"reader"}) {
				t.Fatal("expected verified custom claims")
			}
			reject(t, v, signed(t, tc.method, secret, "", sample()))
		})
	}
}

func TestRejectInvalidClaims(t *testing.T) {
	secret := make([]byte, 64)
	rand.Read(secret)
	v, err := jwt.NewHMAC[claims](secret, jwt.WithIssuer("issuer"))
	if err != nil {
		t.Fatal(err)
	}
	reject(t, v, "invalid")
	reject(t, v, signed(t, sign.SigningMethodHS256, secret, "", sample()))
	for name, change := range map[string]func(sign.MapClaims){
		"wrong issuer":        func(c sign.MapClaims) { c["iss"] = "other" },
		"no subject":          func(c sign.MapClaims) { c["sub"] = "  " },
		"unexpected audience": func(c sign.MapClaims) { c["aud"] = "app" },
		"no expiration":       func(c sign.MapClaims) { delete(c, "exp") },
		"expired":             func(c sign.MapClaims) { c["exp"] = time.Now().Add(-time.Hour).Unix() },
		"future iat":          func(c sign.MapClaims) { c["iat"] = time.Now().Add(time.Hour).Unix() },
		"future nbf":          func(c sign.MapClaims) { c["nbf"] = time.Now().Add(time.Hour).Unix() },
		"invalid roles":       func(c sign.MapClaims) { c["roles"] = 1 },
	} {
		t.Run(name, func(t *testing.T) {
			c := sample()
			change(c)
			reject(t, v, signed(t, sign.SigningMethodHS512, secret, "", c))
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := v.Verify(ctx, ""); !errors.Is(err, context.Canceled) {
		t.Fatal("lost cancellation")
	}
}

func TestRS256(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	pub := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	v, err := jwt.NewRS256[claims](pub, jwt.WithIssuer("issuer"), jwt.WithKeyID("k1"), jwt.WithAudience("app"))
	if err != nil {
		t.Fatal(err)
	}
	c := sample()
	makeToken := func(kid string) string { return signed(t, sign.SigningMethodRS256, key, kid, c) }
	reject(t, v, makeToken("k1"))
	c["aud"] = "other"
	reject(t, v, makeToken("k1"))
	c["aud"] = []string{"other", "app"}
	reject(t, v, makeToken(""))
	reject(t, v, makeToken("k2"))
	reject(t, v, signed(t, sign.SigningMethodRS512, key, "k1", c))
	reject(t, v, signed(t, sign.SigningMethodHS256, pub, "k1", c))
	raw := makeToken("k1")
	for range 8 {
		t.Run("concurrent", func(t *testing.T) {
			t.Parallel()
			got, err := v.Verify(t.Context(), raw)
			if err != nil || got.Subject != "alice" || len(got.Roles) != 1 || got.Roles[0] != "reader" {
				t.Fatal("missing or shared claims")
			}
			got.Roles[0] = "changed"
		})
	}
}

func TestOptions(t *testing.T) {
	secret := make([]byte, 32)
	rand.Read(secret)
	issuer := jwt.WithIssuer("issuer")
	for _, opts := range [][]jwt.Option{
		{}, {nil}, {jwt.WithIssuer(" ")}, {issuer, jwt.WithAudience(" ")},
		{issuer, jwt.WithKeyID("")}, {issuer, jwt.WithLeeway(-time.Second)},
	} {
		if _, err := jwt.NewHMAC[claims](secret, opts...); err == nil {
			t.Fatal("accepted invalid options")
		}
	}
	for _, key := range [][]byte{nil, secret[:31], bytes.Repeat([]byte(" "), 32)} {
		if _, err := jwt.NewHMAC[claims](key, issuer); err == nil {
			t.Fatal("accepted invalid key")
		}
	}
	if _, err := jwt.NewRS256[claims](secret, issuer); err == nil {
		t.Fatal("accepted invalid public key")
	}
	v, err := jwt.NewHMAC[jwt.RegisteredClaims](secret, jwt.WithIssuer(""), issuer,
		jwt.WithAudience("other"), jwt.WithAudience("app"), jwt.WithLeeway(-time.Second), jwt.WithLeeway(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	c := sample()
	c["aud"] = "app"
	c["exp"] = time.Now().Add(-10 * time.Second).Unix()
	if _, err := v.Verify(t.Context(), signed(t, sign.SigningMethodHS256, secret, "", c)); err != nil {
		t.Fatal(err)
	}
}
