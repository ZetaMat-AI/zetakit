package connectclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"connectrpc.com/connect/v2"
	"github.com/ZetaMat-AI/zetakit/balancer"
	"github.com/ZetaMat-AI/zetakit/registry"
)

// WithBalancer sets the per-RPC strategy for NewDiscovered.
func WithBalancer(strategy string) Option {
	return func(o *options) error { o.strategy = strategy; return nil }
}

// Discovered owns a watch and one reusable HTTP/2 pool per active origin.
// Pass Connect to the generated constructor before starting the client.
type Discovered struct {
	Connect *connect.Client
	name    string
	cfg     options
	routes  atomic.Pointer[routes]
	mu      sync.Mutex
	stop    func() error
}

type backend struct {
	endpoint string
	wire     connect.Transport
	pool     *http.Transport
}

type routes struct {
	picker   balancer.Picker
	backends []backend
}

var _ connect.Transport = (*Discovered)(nil)

// NewDiscovered does no I/O. Start once before calling and Close when finished.
func NewDiscovered(name string, opts ...Option) (*Discovered, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("%w: empty service name", ErrInvalidOption)
	}
	d := &Discovered{name: name}
	if err := d.cfg.apply(opts); err != nil {
		return nil, err
	}
	if err := balancer.Validate(d.cfg.strategy); err != nil {
		return nil, err
	}
	d.Connect = remoteClient(d, d.cfg)
	return d, nil
}

// Start waits for the initial snapshot. The startup deadline does not limit RPCs.
func (d *Discovered) Start(ctx context.Context, source registry.Discovery) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stop != nil || source == nil {
		return errors.New("connectclient: missing discovery or already started")
	}
	watcher, err := source.Watch(ctx, d.name)
	if err != nil {
		return err
	}
	items, err := watcher.Next(ctx)
	if err != nil {
		return errors.Join(err, watcher.Close())
	}
	d.replace(items)
	watchCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer d.replace(nil)
		for {
			items, err := watcher.Next(watchCtx)
			if err != nil {
				return
			}
			d.replace(items)
		}
	}()
	d.stop = sync.OnceValue(func() error {
		cancel()
		err := watcher.Close()
		<-done
		return err
	})
	return nil
}

// Close stops picking endpoints and releases the subscription and idle connections.
func (d *Discovered) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stop == nil {
		return nil
	}
	return d.stop()
}

// NewClientStream selects exactly once, including for a long-lived stream.
func (d *Discovered) NewClientStream(ctx context.Context, spec connect.Spec) (connect.ClientStream, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r := d.routes.Load()
	if r == nil {
		return nil, connect.NewError(connect.CodeUnavailable, "no available instances")
	}
	return r.backends[r.picker.Pick()].wire.NewClientStream(ctx, spec)
}

// Only the watch writer mutates the snapshot. Readers keep their chosen transport.
func (d *Discovered) replace(items []registry.Instance) {
	old := map[string]backend{}
	if r := d.routes.Load(); r != nil {
		for _, b := range r.backends {
			old[b.endpoint] = b
		}
	}
	next := &routes{}
	var weights []float64
	seen := map[string]bool{}
	for _, item := range items {
		if item.Name != d.name || item.Validate() != nil {
			continue
		}
		origin, _, err := ParseEndpoint(item.Endpoint)
		if err != nil || (d.cfg.tlsConfig != nil && origin.Scheme != "https") {
			continue
		}
		key := origin.String()
		if seen[key] {
			continue
		}
		seen[key] = true
		b, ok := old[key]
		if !ok {
			b.endpoint = key
			b.wire, b.pool = remoteTransport(origin, d.cfg)
		}
		delete(old, key)
		next.backends = append(next.backends, b)
		weights = append(weights, item.Weight)
	}
	picker, err := balancer.New(d.cfg.strategy, weights)
	if err != nil {
		for _, b := range next.backends {
			old[b.endpoint] = b
		}
		next = nil
	} else {
		next.picker = picker
	}
	d.routes.Store(next)
	for _, b := range old {
		b.pool.CloseIdleConnections()
	}
}
