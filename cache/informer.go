package cache

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
)

// SharedInformer shares one ListWatch and indexed store across all listeners.
// It is single-use. Construct it with NewSharedInformer and do not copy it.
type SharedInformer[K comparable, T, V any] struct {
	source ListWatch[[]T, []Change[K, T], V]
	store  *store[K, T]
	report func(context.Context, error)

	// Serialize subscription replay with publication. Never invoke callbacks
	// or wait for a listener while holding this lock.
	mu        sync.Mutex
	listeners map[*HandlerRegistration]*listener[T]
	workers   sync.WaitGroup
	started   bool
	stopped   bool
	synced    chan struct{}
	done      chan struct{}
	version   V
	connected bool
}

// NewSharedInformer accepts a full object list and ID-based change batches.
// The optional report function receives subscription and indexing failures.
func NewSharedInformer[K comparable, T, V any](
	source ListWatch[[]T, []Change[K, T], V],
	key KeyFunc[K, T],
	indexers Indexers[T],
	report func(context.Context, error),
) (*SharedInformer[K, T, V], error) {
	if source == nil {
		return nil, errors.New("cache: informer requires a source")
	}
	s, err := newStore(key, indexers)
	if err != nil {
		return nil, err
	}
	return &SharedInformer[K, T, V]{
		source:    source,
		store:     s,
		report:    report,
		listeners: make(map[*HandlerRegistration]*listener[T]),
		synced:    make(chan struct{}),
		done:      make(chan struct{}),
	}, nil
}

// readView intentionally excludes the underlying store's mutation methods.
type readView[K comparable, T any] struct{ IndexReader[K, T] }

// GetStore returns the live, read-only object store.
func (i *SharedInformer[K, T, V]) GetStore() StoreReader[K, T] { return readView[K, T]{i.store} }

// GetIndexer returns the live, read-only secondary indexes.
func (i *SharedInformer[K, T, V]) GetIndexer() IndexReader[K, T] { return readView[K, T]{i.store} }

// AddIndexers atomically registers and backfills additional indexes.
func (i *SharedInformer[K, T, V]) AddIndexers(indexers Indexers[T]) error {
	return i.store.AddIndexers(indexers)
}

// HasSynced indicates completion of the first successful reconciliation.
// It remains true across reconnects and does not wait for handler delivery.
func (i *SharedInformer[K, T, V]) HasSynced() bool {
	select {
	case <-i.synced:
		return true
	default:
		return false
	}
}

// WaitForCacheSync waits for the first successful reconciliation.
// It returns false on cancellation or shutdown before the first sync.
func (i *SharedInformer[K, T, V]) WaitForCacheSync(ctx context.Context) bool {
	select {
	case <-i.synced:
		return true
	case <-ctx.Done():
		return false
	case <-i.done:
		return i.HasSynced()
	}
}

// LastSyncVersion returns the last committed read-only cursor and whether
// the watch is currently synchronized. During outages reads may be stale.
func (i *SharedInformer[K, T, V]) LastSyncVersion() (V, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.version, i.connected
}

// AddEventHandler starts a sequential subscription. Late subscribers first
// receive the current objects, then changes committed after their registration.
func (i *SharedInformer[K, T, V]) AddEventHandler(handler ResourceEventHandler[T]) (*HandlerRegistration, error) {
	if handler == nil {
		return nil, errors.New("cache: missing event handler")
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.stopped {
		return nil, errors.New("cache: informer stopped")
	}
	reg := &HandlerRegistration{stop: make(chan struct{})}
	l := &listener[T]{reg: reg, handler: handler, queue: make(chan delivery[T], pendingBatches)}
	if i.HasSynced() {
		objects := i.store.List()
		events := make([]notification[T], 0, len(objects))
		for _, obj := range objects {
			events = append(events, notification[T]{kind: Added, current: obj})
		}
		// The queue is new, buffered and has no other senders yet.
		l.queue <- delivery[T]{events: events, initial: true}
	}
	i.listeners[reg] = l
	if i.started {
		i.workers.Go(l.run)
	}
	return reg, nil
}

// RemoveEventHandler cancels pending delivery without waiting for an in-flight
// callback. A handler may remove itself. Unknown registrations are ignored.
func (i *SharedInformer[K, T, V]) RemoveEventHandler(reg *HandlerRegistration) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if _, ok := i.listeners[reg]; ok {
		delete(i.listeners, reg)
		close(reg.stop)
	}
}

// Run owns one reflector loop and waits for all listener workers on shutdown.
// Cancel ctx to stop. A second Run returns an error.
func (i *SharedInformer[K, T, V]) Run(ctx context.Context) error {
	i.mu.Lock()
	if i.started {
		i.mu.Unlock()
		return errors.New("cache: informer already started")
	}
	i.started = true
	for _, l := range i.listeners {
		i.workers.Go(l.run)
	}
	i.mu.Unlock()
	defer i.shutdown()

	loop := reflectorLoop[[]T, []Change[K, T], V]{
		source:  i.source,
		report:  i.report,
		publish: i.publish,
		disconnected: func() {
			i.mu.Lock()
			i.connected = false
			i.mu.Unlock()
		},
	}
	return loop.run(ctx)
}

func (i *SharedInformer[K, T, V]) shutdown() {
	i.mu.Lock()
	i.stopped = true
	close(i.done)
	for reg := range i.listeners {
		close(reg.stop)
	}
	clear(i.listeners)
	i.mu.Unlock()
	i.workers.Wait()
}

func (i *SharedInformer[K, T, V]) publish(ctx context.Context, initial *[]T, result Result[[]Change[K, T], V]) error {
	i.mu.Lock()
	var events []notification[T]
	if err := i.store.commit(initial, result.Batch, &events); err != nil {
		i.mu.Unlock()
		return err
	}
	first := !i.HasSynced()
	i.version, i.connected = result.Version, true
	if first {
		close(i.synced)
	}
	if !first && len(events) == 0 {
		i.mu.Unlock()
		return nil
	}
	listeners := slices.Collect(maps.Values(i.listeners))
	i.mu.Unlock()

	batch := delivery[T]{events: events, initial: first}
	for _, l := range listeners {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-l.reg.stop:
		case l.queue <- batch:
		}
	}
	return nil
}
