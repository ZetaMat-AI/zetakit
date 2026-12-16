// Package aggregate tracks pending domain events and the last committed version.
// It has no dependency on storage, serialization, or message delivery.
package aggregate

import (
	"crypto/rand"
	"slices"
	"time"
)

// Aggregate exposes the read side of an aggregate root.
type Aggregate[ID comparable] interface {
	ID() ID
	Version() int64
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

// Root belongs to one command. Do not copy it after use or mutate it concurrently.
// Keep it private on the business type so only domain methods can raise events.
type Root[ID comparable] struct {
	id      ID
	version int64
	pending []Event[ID]
}

var _ Aggregate[string] = (*Root[string])(nil)

// New creates an unsaved root. Business code raises its creation event.
func New[ID comparable](id ID) Root[ID] { return Root[ID]{id: id} }

// Restore loads a persisted version without raising an event.
func Restore[ID comparable](id ID, version int64) Root[ID] {
	return Root[ID]{id: id, version: version}
}

// ID returns the stable business identifier.
func (r *Root[ID]) ID() ID { return r.id }

// Version returns the last persisted version, or zero before the first save.
func (r *Root[ID]) Version() int64 { return r.version }

// Raise records an immutable fact in occurrence order. It performs no I/O.
func (r *Root[ID]) Raise(payload Payload) {
	r.pending = append(r.pending, Event[ID]{ID: rand.Text(), AggregateID: r.id, OccurredAt: time.Now().UTC(), Payload: payload})
}

// Events returns a copy of pending envelopes, without draining them.
func (r *Root[ID]) Events() []Event[ID] { return slices.Clone(r.pending) }

// MarkCommitted acknowledges all pending events after the outer transaction commits.
// The caller supplies the version returned by storage.
func (r *Root[ID]) MarkCommitted(version int64) {
	r.version = version
	r.pending = nil
}
