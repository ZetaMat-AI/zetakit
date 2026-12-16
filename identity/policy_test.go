package identity_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ZetaMat-AI/zetakit/apperr"
	"github.com/ZetaMat-AI/zetakit/identity"
)

func TestRequire(t *testing.T) {
	const read, write, admin identity.Code = "read", "write", "admin"
	ctx := identity.WithPrincipal(t.Context(), identity.New("alice", read, write))
	for _, tc := range []struct {
		name string
		ctx  context.Context
		rule identity.Condition
		want error
		kind apperr.Kind
	}{
		{"public", t.Context(), identity.Public(), nil, ""},
		{"anonymous", t.Context(), read, identity.ErrUnauthenticated, apperr.Unauthenticated},
		{"nested", ctx, identity.All(read, identity.Any(write, admin)), nil, ""},
		{"missing", ctx, identity.All(read, admin), identity.ErrForbidden, apperr.PermissionDenied},
		{"case sensitive", ctx, identity.Code("READ"), identity.ErrForbidden, apperr.PermissionDenied},
		{"empty", ctx, identity.All(), identity.ErrForbidden, apperr.PermissionDenied},
		{"invalid branch", ctx, identity.Any(read, identity.Code("")), identity.ErrForbidden, apperr.PermissionDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := identity.Require(tc.ctx, tc.rule)
			kind, _ := apperr.Classify(err)
			if !errors.Is(err, tc.want) || kind != tc.kind {
				t.Fatalf("Require = %v (%q), want %v (%q)", err, kind, tc.want, tc.kind)
			}
		})
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := identity.Require(canceled, read); !errors.Is(err, context.Canceled) {
		t.Fatalf("lost cancellation: %v", err)
	}
}
