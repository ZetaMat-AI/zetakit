package cache

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
	"time"
)

const (
	initialRetryDelay = time.Second
	maxRetryDelay     = 30 * time.Second
)

// Reflector applies batches serially and publishes a view and its version
// together. Construct it with NewReflector and never copy it after first use.
type Reflector[T, B, V any] struct {
	source  ListWatch[T, B, V]
	apply   func(context.Context, T, B) (T, error)
	report  func(context.Context, error)
	running atomic.Bool
	current atomic.Pointer[Snapshot[T, V]]
}

// NewReflector requires a source and an apply function. Apply must not mutate
// its inputs, including shared maps and slices. The optional report callback
// runs synchronously before each retry and may be nil.
func NewReflector[T, B, V any](
	source ListWatch[T, B, V],
	apply func(context.Context, T, B) (T, error),
	report func(context.Context, error),
) (*Reflector[T, B, V], error) {
	if source == nil || apply == nil {
		return nil, errors.New("cache: source and apply are required")
	}
	return &Reflector[T, B, V]{source: source, apply: apply, report: report}, nil
}

// Current returns false until the first successful reconciliation and while
// disconnected or stopped. Callers must treat the entire snapshot as read-only.
func (r *Reflector[T, B, V]) Current() (Snapshot[T, V], bool) {
	if s := r.current.Load(); s != nil {
		return *s, true
	}
	return Snapshot[T, V]{}, false
}

// Run blocks until cancellation and returns ctx.Err(). Only one Run can be
// active. A new Run starts with a fresh List.
func (r *Reflector[T, B, V]) Run(ctx context.Context) error {
	if !r.running.CompareAndSwap(false, true) {
		return errors.New("cache: reflector already running")
	}
	defer r.running.Store(false)

	var value T
	loop := reflectorLoop[T, B, V]{
		source:       r.source,
		report:       r.report,
		disconnected: func() { r.current.Store(nil) },
		publish: func(ctx context.Context, initial *T, result Result[B, V]) error {
			if initial != nil {
				value = *initial
			}
			next, err := r.apply(ctx, value, result.Batch)
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			value = next
			r.current.Store(&Snapshot[T, V]{Value: next, Version: result.Version})
			return nil
		},
	}
	return loop.run(ctx)
}

// reflectorLoop drives both atomic snapshots and indexed stores. A nil initial
// value means the sink can resume from its previously published state.
type reflectorLoop[T, B, V any] struct {
	source       ListWatch[T, B, V]
	publish      func(context.Context, *T, Result[B, V]) error
	disconnected func()
	report       func(context.Context, error)
	version      V
	resumable    bool
}

func (r *reflectorLoop[T, B, V]) run(ctx context.Context) error {
	delay := initialRetryDelay
	for ctx.Err() == nil {
		progress, err := r.follow(ctx)
		if ctx.Err() != nil {
			break
		}
		if progress {
			delay = initialRetryDelay
		}
		if errors.Is(err, ErrExpired) {
			r.resumable = false
		}
		if r.report != nil {
			r.report(ctx, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
			delay = min(delay*2, maxRetryDelay)
		}
	}
	return ctx.Err()
}

func (r *reflectorLoop[T, B, V]) follow(ctx context.Context) (bool, error) {
	var initial *T
	since := r.version
	if !r.resumable {
		snapshot, err := r.source.List(ctx)
		if err != nil {
			return false, fmt.Errorf("cache: list: %w", err)
		}
		initial, since = &snapshot.Value, snapshot.Version
	}
	life, cancel := context.WithCancel(ctx)
	stream, err := r.source.Watch(life, since)
	if err != nil {
		cancel()
		return false, fmt.Errorf("cache: watch: %w", err)
	}
	if stream == nil {
		cancel()
		return false, errors.New("cache: nil watch")
	}
	defer stream.Stop()
	defer cancel()
	defer r.disconnected()

	results := stream.ResultChan()
	if results == nil {
		return false, errors.New("cache: nil result channel")
	}
	progress := false
	for {
		select {
		case <-ctx.Done():
			return progress, ctx.Err()
		case result, ok := <-results:
			if !ok {
				return progress, fmt.Errorf("cache: disconnected: %w", io.EOF)
			}
			if result.Err != nil {
				return progress, fmt.Errorf("cache: receive: %w", result.Err)
			}
			if err := ctx.Err(); err != nil {
				return progress, err
			}
			if err := r.publish(ctx, initial, result); err != nil {
				return progress, fmt.Errorf("cache: apply: %w", err)
			}
			r.version, r.resumable = result.Version, true
			progress, initial = true, nil
		}
	}
}
