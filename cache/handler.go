package cache

import "sync/atomic"

// ResourceEventHandler observes committed objects in order for one registration.
// Events may be coalesced within a batch. Callback arguments are read-only.
// Callbacks must return promptly. Hand off expensive work to a separate worker.
type ResourceEventHandler[T any] interface {
	OnAdd(obj T, initial bool)
	OnUpdate(old, current T)
	OnDelete(old T)
}

// ResourceEventHandlerFuncs adapts optional callbacks to ResourceEventHandler.
type ResourceEventHandlerFuncs[T any] struct {
	AddFunc    func(obj T, initial bool)
	UpdateFunc func(old, current T)
	DeleteFunc func(old T)
}

// OnAdd marks initial list and late subscriber replay with initial=true.
func (f ResourceEventHandlerFuncs[T]) OnAdd(obj T, initial bool) {
	if f.AddFunc != nil {
		f.AddFunc(obj, initial)
	}
}

// OnUpdate supplies the previous and current objects.
func (f ResourceEventHandlerFuncs[T]) OnUpdate(old, current T) {
	if f.UpdateFunc != nil {
		f.UpdateFunc(old, current)
	}
}

// OnDelete supplies the last known object for an ID-only deletion.
func (f ResourceEventHandlerFuncs[T]) OnDelete(old T) {
	if f.DeleteFunc != nil {
		f.DeleteFunc(old)
	}
}

// HandlerRegistration belongs to one informer and must not be copied.
type HandlerRegistration struct {
	stop   chan struct{}
	synced atomic.Bool
}

// HasSynced reports whether this handler has processed its initial replay.
func (r *HandlerRegistration) HasSynced() bool { return r.synced.Load() }

type delivery[T any] struct {
	events  []notification[T]
	initial bool
}

// A bounded queue decouples short callback delays without dropping events.
// Sustained overload backpressures the producer outside the informer lock.
const pendingBatches = 16

type listener[T any] struct {
	reg     *HandlerRegistration
	handler ResourceEventHandler[T]
	queue   chan delivery[T]
}

func (l *listener[T]) run() {
	for {
		select {
		case <-l.reg.stop:
			return
		case batch := <-l.queue:
			for _, event := range batch.events {
				select {
				case <-l.reg.stop:
					return
				default:
				}
				switch event.kind {
				case Added:
					l.handler.OnAdd(event.current, batch.initial)
				case Modified:
					l.handler.OnUpdate(event.old, event.current)
				case Deleted:
					l.handler.OnDelete(event.old)
				}
			}
			if batch.initial {
				l.reg.synced.Store(true)
			}
		}
	}
}
