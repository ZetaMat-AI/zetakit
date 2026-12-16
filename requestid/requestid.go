// Package requestid associates a fresh, server-generated ID with a request.
package requestid

import (
	"context"
	"crypto/rand"
)

// Header is the response header used to correlate requests with logs.
const Header = "X-Request-ID"

type key struct{}

// New derives a context with a fresh ID, even when the parent has one.
func New(ctx context.Context) context.Context {
	return context.WithValue(ctx, key{}, rand.Text())
}

// FromContext returns the local request ID, or an empty string when absent.
func FromContext(ctx context.Context) string {
	id, _ := ctx.Value(key{}).(string)
	return id
}
