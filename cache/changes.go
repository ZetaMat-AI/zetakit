package cache

import (
	"context"
	"errors"
	"time"
)

// WatchChanges adapts a notification source to a Watch. Establish the
// subscription before calling it. Reconcile runs immediately, on each wakeup
// and periodically when interval is positive. A zero interval disables polling.
//
// The caller owns changes and its subscription. Use a capacity-one channel
// with nonblocking sends to coalesce wakeups. Closing changes ends the watch.
// Reconcile must honor cancellation and never mutate the supplied version.
func WatchChanges[B, V any](
	ctx context.Context,
	since V,
	changes <-chan struct{},
	interval time.Duration,
	reconcile func(context.Context, V) (B, V, error),
) (Watch[B, V], error) {
	if changes == nil || reconcile == nil || interval < 0 {
		return nil, errors.New("cache: invalid notification source, reconciliation function or interval")
	}
	life, cancel := context.WithCancel(ctx)
	w := &changeWatch[B, V]{
		results: make(chan Result[B, V]),
		cancel:  cancel,
		done:    make(chan struct{}),
	}
	go func() {
		defer close(w.done)
		defer close(w.results)
		defer cancel()
		var tick <-chan time.Time
		if interval > 0 {
			timer := time.NewTicker(interval)
			defer timer.Stop()
			tick = timer.C
		}
		for life.Err() == nil {
			batch, version, err := reconcile(life, since)
			select {
			case <-life.Done():
				return
			case w.results <- Result[B, V]{Batch: batch, Version: version, Err: err}:
			}
			if err != nil {
				return
			}
			since = version
			select {
			case <-life.Done():
				return
			case _, ok := <-changes:
				if !ok {
					return
				}
			case <-tick:
			}
		}
	}()
	return w, nil
}

type changeWatch[B, V any] struct {
	results chan Result[B, V]
	cancel  context.CancelFunc
	done    chan struct{}
}

func (w *changeWatch[B, V]) ResultChan() <-chan Result[B, V] { return w.results }

func (w *changeWatch[B, V]) Stop() {
	w.cancel()
	<-w.done
}
