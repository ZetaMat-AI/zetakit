package event

import (
	"context"
	"errors"
	"reflect"
)

// Subscription handles one concrete payload type after commit. E is the envelope.
type Subscription[E any] struct {
	kind reflect.Type
	call func(context.Context, E, any) error
}

// TxSubscription handles one concrete payload type inside the caller's transaction.
type TxSubscription[Tx, E any] struct {
	kind reflect.Type
	call func(context.Context, Tx, E, any) error
}

// Subscribe binds a local handler to T. Values and pointers are distinct types.
// The handler receives both the original envelope and the typed payload.
func Subscribe[T, E any](handle func(context.Context, E, T) error) Subscription[E] {
	if handle == nil {
		return Subscription[E]{}
	}
	return Subscription[E]{
		kind: reflect.TypeFor[T](),
		call: func(ctx context.Context, e E, p any) error { return handle(ctx, e, p.(T)) },
	}
}

// SubscribeTx binds a handler to T. Returning an error aborts dispatch.
func SubscribeTx[T, Tx, E any](handle func(context.Context, Tx, E, T) error) TxSubscription[Tx, E] {
	if handle == nil {
		return TxSubscription[Tx, E]{}
	}
	return TxSubscription[Tx, E]{
		kind: reflect.TypeFor[T](),
		call: func(ctx context.Context, tx Tx, e E, p any) error { return handle(ctx, tx, e, p.(T)) },
	}
}

// Option configures a dispatcher at construction time.
type Option[Tx, E any] func(*Dispatcher[Tx, E]) error

// WithSubscriptions indexes subscribers by exact Go type. payload must extract
// the immutable payload from the envelope. A later option replaces this index.
func WithSubscriptions[Tx, E any](payload func(E) any, tx []TxSubscription[Tx, E], after []Subscription[E]) Option[Tx, E] {
	return func(d *Dispatcher[Tx, E]) error {
		if payload == nil {
			return errors.New("event: missing payload extractor")
		}
		d.payload = payload
		d.byTx = make(map[reflect.Type][]TxSubscription[Tx, E])
		for _, sub := range tx {
			if sub.kind == nil || sub.kind.Kind() == reflect.Interface {
				return errors.New("event: transactional subscription requires a handler and concrete type")
			}
			d.byTx[sub.kind] = append(d.byTx[sub.kind], sub)
		}
		d.byType = make(map[reflect.Type][]Subscription[E])
		for _, sub := range after {
			if sub.kind == nil || sub.kind.Kind() == reflect.Interface {
				return errors.New("event: subscription requires a handler and concrete type")
			}
			d.byType[sub.kind] = append(d.byType[sub.kind], sub)
		}
		return nil
	}
}
