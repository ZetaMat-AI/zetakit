package configcenter

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// ErrLoad distinguishes an unavailable source from an invalid document.
var ErrLoad = errors.New("configcenter: load failed")

const maxRetryDelay = 30 * time.Second

// Snapshot holds the latest validated value. The zero value returns the zero T.
// Treat the result, including nested slices and maps, as immutable.
type Snapshot[T any] struct{ current atomic.Pointer[T] }

// New provides a local default before a remote binding is started.
func New[T any](initial T) *Snapshot[T] {
	s := new(Snapshot[T])
	s.current.Store(&initial)
	return s
}

// Current reads one consistent snapshot without blocking a reload.
func (s *Snapshot[T]) Current() T {
	if p := s.current.Load(); p != nil {
		return *p
	}
	var zero T
	return zero
}

type options struct {
	watch    bool
	interval time.Duration
	report   func(error)
}

// Option customizes a binding. Later values override earlier ones.
type Option func(*options)

// WithWatch enables provider notifications.
func WithWatch() Option { return func(o *options) { o.watch = true } }

// WithPollInterval periodically reconciles the source. Zero disables polling.
func WithPollInterval(interval time.Duration) Option {
	return func(o *options) { o.interval = interval }
}

// WithErrorHandler reports rejected updates. Never log raw provider or decoder
// errors without reviewing their contents. The handler runs on the reload worker.
func WithErrorHandler(report func(error)) Option { return func(o *options) { o.report = report } }

// Bind takes ownership of source. It validates an initial document synchronously
// and returns an idempotent stop function. Use one binding per snapshot.
// The startup context only bounds initialization. A failed update keeps the last value.
func (s *Snapshot[T]) Bind(ctx context.Context, source Source, decode func([]byte) (T, error), opts ...Option) (func() error, error) {
	if source == nil {
		return nil, errors.New("configcenter: missing source")
	}
	stop, err := s.start(ctx, source, decode, opts)
	if err != nil {
		return nil, errors.Join(err, source.Close())
	}
	return stop, nil
}

func (s *Snapshot[T]) start(ctx context.Context, source Source, decode func([]byte) (T, error), opts []Option) (func() error, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if decode == nil {
		return nil, errors.New("configcenter: missing decoder")
	}
	var o options
	for _, apply := range opts {
		if apply == nil {
			return nil, errors.New("configcenter: nil option")
		}
		apply(&o)
	}
	if o.interval < 0 {
		return nil, errors.New("configcenter: invalid polling interval")
	}
	changed := make(chan struct{}, 1)
	if o.watch {
		notifier, ok := source.(Notifier)
		if !ok {
			return nil, errors.New("configcenter: source does not support notifications")
		}
		// Subscribe first to avoid losing a change between the initial load and Watch.
		if err := notifier.Watch(func() {
			select {
			case changed <- struct{}{}:
			default:
			}
		}); err != nil {
			return nil, err
		}
	}
	reload := s.loader(source, decode)
	if err := reload(ctx); err != nil {
		return nil, err
	}
	if !o.watch && o.interval == 0 {
		return sync.OnceValue(source.Close), nil
	}
	life, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	go func() {
		defer close(done)
		var tick <-chan time.Time
		if o.interval > 0 {
			timer := time.NewTicker(o.interval)
			defer timer.Stop()
			tick = timer.C
		}
		var retry <-chan time.Time
		delay := time.Second
		for {
			select {
			case <-life.Done():
				return
			case <-changed:
			case <-tick:
			case <-retry:
			}
			err := reload(life)
			if err != nil && life.Err() == nil && o.report != nil {
				o.report(err)
			}
			// A provider may only send one notification. Reconcile a failed
			// read even if no further changes arrive. Poll-only sources have a ticker.
			if o.watch && errors.Is(err, ErrLoad) {
				retry = time.After(delay)
				delay = min(delay*2, maxRetryDelay)
				continue
			}
			retry = nil
			delay = time.Second
		}
	}()
	return sync.OnceValue(func() error {
		cancel()
		<-done
		return source.Close()
	}), nil
}

// The worker serializes reloads. Repeated notifications of the same document
// should neither rebuild state nor repeat the same validation warning.
func (s *Snapshot[T]) loader(source Source, decode func([]byte) (T, error)) func(context.Context) error {
	var previous [sha256.Size]byte
	var seen bool
	return func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		data, err := source.Load(ctx)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrLoad, err)
		}
		sum := sha256.Sum256(data)
		if seen && sum == previous {
			return nil
		}
		previous, seen = sum, true
		value, err := decode(data)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		s.current.Store(&value)
		return nil
	}
}
