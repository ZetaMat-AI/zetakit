package registry

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
)

// Memory is a process-local registry. Endpoints are unique within each service.
type Memory struct {
	mu       sync.Mutex
	services map[string]map[string]Instance
	watchers map[string]map[*Subscription]struct{}
}

var _ Registry = (*Memory)(nil)

// NewMemory creates an empty registry shared by producers and consumers.
func NewMemory() *Memory {
	return &Memory{services: make(map[string]map[string]Instance), watchers: make(map[string]map[*Subscription]struct{})}
}

// Register inserts or updates a service endpoint.
func (m *Memory) Register(ctx context.Context, i Instance) error { return m.change(ctx, i, true) }

// Deregister is idempotent. An old owner cannot remove a replacement with a different ID.
func (m *Memory) Deregister(ctx context.Context, i Instance) error { return m.change(ctx, i, false) }

func (m *Memory) change(ctx context.Context, i Instance, add bool) error {
	if err := i.Validate(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	instances := m.services[i.Name]
	if add {
		if instances == nil {
			instances = make(map[string]Instance)
			m.services[i.Name] = instances
		}
		i.Metadata = maps.Clone(i.Metadata)
		instances[i.Endpoint] = i
	} else {
		if current, ok := instances[i.Endpoint]; !ok || current.ID != i.ID {
			return nil
		}
		delete(instances, i.Endpoint)
		if len(instances) == 0 {
			delete(m.services, i.Name)
		}
	}
	if len(m.watchers[i.Name]) == 0 {
		return nil
	}
	snapshot := m.snapshot(i.Name)
	for s := range m.watchers[i.Name] {
		s.Update(snapshot)
	}
	return nil
}

func (m *Memory) snapshot(name string) []Instance {
	items := m.services[name]
	out := make([]Instance, 0, len(items))
	for _, key := range slices.Sorted(maps.Keys(items)) {
		out = append(out, items[key])
	}
	return out
}

// Resolve returns a detached snapshot ordered by endpoint.
func (m *Memory) Resolve(ctx context.Context, name string) ([]Instance, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return clone(m.snapshot(name)), nil
}

// Watch installs a subscription atomically with the initial snapshot.
func (m *Memory) Watch(ctx context.Context, name string) (Watcher, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("registry: missing service name")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.watchers[name] == nil {
		m.watchers[name] = make(map[*Subscription]struct{})
	}
	var s *Subscription
	s = NewSubscription(func() error {
		m.mu.Lock()
		defer m.mu.Unlock()
		delete(m.watchers[name], s)
		if len(m.watchers[name]) == 0 {
			delete(m.watchers, name)
		}
		return nil
	})
	m.watchers[name][s] = struct{}{}
	s.Update(m.snapshot(name))
	return s, nil
}

// NewStatic returns a read-only discovery source for configured endpoints.
func NewStatic(items ...Instance) (Discovery, error) {
	m := NewMemory()
	for _, i := range items {
		if err := m.Register(context.Background(), i); err != nil {
			return nil, err
		}
	}
	return struct{ Discovery }{m}, nil
}
