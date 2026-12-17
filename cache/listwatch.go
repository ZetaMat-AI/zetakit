// Package cache maintains immutable local views of versioned resources.
package cache

import (
	"context"
	"errors"
)

// ErrExpired asks a Reflector to discard its baseline and perform a fresh List.
var ErrExpired = errors.New("cache: version expired")

// Snapshot pairs an immutable view with the exact cursor used to build it.
// V is opaque. It may be a map and need not be comparable.
type Snapshot[T, V any] struct {
	Value   T
	Version V
}

// ListWatch provides consistent snapshots and resumable batches. Watch must
// cover changes since the supplied version, including the List-to-Watch gap.
// Its first result completes initial reconciliation, even if the batch is empty.
// Return ErrExpired if the requested version can no longer be reconciled.
type ListWatch[T, B, V any] interface {
	List(ctx context.Context) (Snapshot[T, V], error)
	Watch(ctx context.Context, since V) (Watch[B, V], error)
}

// Result contains one immutable batch and its resulting version, or a terminal
// error. A closed channel without a terminal error also signals disconnection.
type Result[B, V any] struct {
	Batch   B
	Version V
	Err     error
}

// Watch has a single reader. Stop must unblock senders, release resources and
// wait for termination. Only the producer closes the result channel.
type Watch[B, V any] interface {
	ResultChan() <-chan Result[B, V]
	Stop()
}
