// Package aggregate tracks pending domain events and optional committed versions.
// It has no dependency on storage, serialization, or message delivery.
package aggregate

import (
	"crypto/rand"
	"errors"
	"slices"
	"time"
)

// Aggregate exposes the read side of an aggregate root.
type Aggregate[ID comparable] interface {
	ID() ID
	Events() []Event[ID]
}

// Payload describes a business fact. Use immutable values, not live model pointers.
type Payload interface {
	EventName() string
}

// Event carries metadata assigned once, before any persistence or delivery retry.
type Event[ID comparable] struct {
	ID          string
	AggregateID ID
	OccurredAt  time.Time
	Payload     Payload
}

// Option configures a root at construction. Later options take precedence.
type Option func(*options)

type options struct {
	version   int64
	versioned bool
}

// WithVersion enables optimistic version tracking. Use zero for a new root
// or the last committed version when loading a snapshot.
func WithVersion(version int64) Option {
	return func(o *options) {
		o.versioned = true
		o.version = version
	}
}

// Root belongs to one command. Do not copy it after use or mutate it concurrently.
// Keep it private on the business type so only domain methods can raise events.
type Root[ID comparable] struct {
	id        ID
	version   int64
	versioned bool
	pending   []Event[ID]
}

var _ Aggregate[string] = (*Root[string])(nil)

// New initializes an ID without raising events. Version tracking is opt-in.
func New[ID comparable](id ID, opts ...Option) Root[ID] {
	var cfg options
	for _, apply := range opts {
		if apply != nil {
			apply(&cfg)
		}
	}
	return Root[ID]{id: id, version: cfg.version, versioned: cfg.versioned}
}

// Restore loads an existing versioned snapshot without raising events.
func Restore[ID comparable](id ID, version int64) Root[ID] {
	return New(id, WithVersion(version))
}

// HasVersion distinguishes a new versioned aggregate at zero from an unversioned one.
func (r *Root[ID]) HasVersion() bool { return r.versioned }

// Version returns the last committed version, or zero if tracking is disabled.
func (r *Root[ID]) Version() int64 { return r.version }

// ID returns the stable business identifier.
func (r *Root[ID]) ID() ID { return r.id }

// Raise records an immutable fact in occurrence order. It performs no I/O.
func (r *Root[ID]) Raise(payload Payload) {
	r.pending = append(r.pending, Event[ID]{ID: rand.Text(), AggregateID: r.id, OccurredAt: time.Now().UTC(), Payload: payload})
}

// Events returns a copy of pending envelopes, without draining them.
func (r *Root[ID]) Events() []Event[ID] { return slices.Clone(r.pending) }

// ErrVersionMismatch means the number of supplied versions does not match
// the configured mode. It does not indicate a failed storage transaction.
var ErrVersionMismatch = errors.New("aggregate: committed version does not match version tracking mode")

// MarkCommitted acknowledges pending events after a successful save. Supply
// exactly one storage version when tracking is enabled, otherwise none.
// On error the pending events and previous version remain unchanged.
func (r *Root[ID]) MarkCommitted(version ...int64) error {
	expected := 0
	if r.versioned {
		expected = 1
	}
	if len(version) != expected {
		return ErrVersionMismatch
	}
	if r.versioned {
		r.version = version[0]
	}
	r.pending = nil
	return nil
}
