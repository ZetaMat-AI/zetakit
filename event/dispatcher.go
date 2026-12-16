// Package event dispatches typed events synchronously within a transaction or
// after commit. The caller owns the transaction and decides when each phase runs.
package event

import (
	"context"
	"errors"
	"reflect"
	"slices"
)

// Transactional runs with the caller's transaction. Return an error to abort.
// Do not commit, retain the transaction or perform external I/O.
type Transactional[Tx, E any] func(context.Context, Tx, E) error

// AfterCommit handles a committed fact locally. Use a transactional outbox
// instead for work that must survive a process exit.
type AfterCommit[E any] func(context.Context, E) error

// Dispatcher is immutable after construction. Its zero value has no subscribers.
// Concurrent callers must supply concurrency-safe handlers and error reporting.
type Dispatcher[Tx, E any] struct {
	transactional []Transactional[Tx, E]
	after         []AfterCommit[E]
	report        func(context.Context, error)
	payload       func(E) any
	byTx          map[reflect.Type][]TxSubscription[Tx, E]
	byType        map[reflect.Type][]Subscription[E]
}

// New snapshots both handler lists. Handlers for all events run before typed
// subscriptions in the same phase. report is required for local handlers so
// failures are observable without turning a committed write into a failed one.
func New[Tx, E any](transactional []Transactional[Tx, E], after []AfterCommit[E], report func(context.Context, error), opts ...Option[Tx, E]) (Dispatcher[Tx, E], error) {
	var d Dispatcher[Tx, E]
	if slices.ContainsFunc(transactional, func(h Transactional[Tx, E]) bool { return h == nil }) ||
		slices.ContainsFunc(after, func(h AfterCommit[E]) bool { return h == nil }) {
		return d, errors.New("event: nil handler")
	}
	for _, opt := range opts {
		if opt == nil {
			return Dispatcher[Tx, E]{}, errors.New("event: nil option")
		}
		if err := opt(&d); err != nil {
			return Dispatcher[Tx, E]{}, err
		}
	}
	if (len(after) > 0 || len(d.byType) > 0) && report == nil {
		return Dispatcher[Tx, E]{}, errors.New("event: after-commit handlers require an error reporter")
	}
	d.transactional = slices.Clone(transactional)
	d.after = slices.Clone(after)
	d.report = report
	return d, nil
}

// InTransaction stops at the first error. The caller must roll back on error.
func (d Dispatcher[Tx, E]) InTransaction(ctx context.Context, tx Tx, e E) error {
	for _, handle := range d.transactional {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := handle(ctx, tx, e); err != nil {
			return err
		}
	}
	if len(d.byTx) == 0 {
		return ctx.Err()
	}
	payload := d.payload(e)
	for _, sub := range d.byTx[reflect.TypeOf(payload)] {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := sub.call(ctx, tx, e, payload); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// AfterCommit runs each handler for each event in the order supplied, using
// the original context. Errors are reported and do not stop later handlers.
func (d Dispatcher[Tx, E]) AfterCommit(ctx context.Context, events ...E) {
	for _, e := range events {
		for _, handle := range d.after {
			if err := handle(ctx, e); err != nil {
				d.report(ctx, err)
			}
		}
		if len(d.byType) == 0 {
			continue
		}
		payload := d.payload(e)
		for _, sub := range d.byType[reflect.TypeOf(payload)] {
			if err := sub.call(ctx, e, payload); err != nil {
				d.report(ctx, err)
			}
		}
	}
}
