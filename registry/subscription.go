package registry

import (
	"context"
	"io"
	"sync"
)

// Subscription turns callback updates into coalesced snapshots for a single reader.
type Subscription struct {
	mu      sync.Mutex
	pending []Instance
	changed chan struct{}
	closed  bool
	close   func() error
}

var _ Watcher = (*Subscription)(nil)

// NewSubscription calls stop exactly once, outside the snapshot lock.
func NewSubscription(stop func() error) *Subscription {
	s := &Subscription{changed: make(chan struct{}, 1)}
	s.close = sync.OnceValue(func() error {
		s.mu.Lock()
		s.closed = true
		close(s.changed)
		s.mu.Unlock()
		if stop == nil {
			return nil
		}
		return stop()
	})
	return s
}

// Update replaces the entire set, including an empty set when all instances leave.
func (s *Subscription) Update(items []Instance) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.pending = clone(items)
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

// Next waits for the current snapshot or a subsequent change.
func (s *Subscription) Next(ctx context.Context) ([]Instance, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.changed:
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, io.EOF
	}
	// An update may have arrived between the receive and taking the lock.
	select {
	case <-s.changed:
	default:
	}
	items := s.pending
	s.pending = nil
	return items, nil
}

// Close stops delivery and releases the upstream subscription.
func (s *Subscription) Close() error { return s.close() }
