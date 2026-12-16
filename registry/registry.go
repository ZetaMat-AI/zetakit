// Package registry defines protocol-independent service registration and discovery.
package registry

import (
	"context"
	"errors"
	"maps"
	"math"
	"strings"
)

// Instance identifies one advertised origin. A zero weight defaults to one.
type Instance struct {
	ID       string
	Name     string
	Endpoint string
	Weight   float64
	Metadata map[string]string
}

// Validate checks the identity and weight. Consumers validate the protocol.
func (i Instance) Validate() error {
	if strings.TrimSpace(i.Name) == "" || strings.TrimSpace(i.Endpoint) == "" || i.Weight < 0 || math.IsNaN(i.Weight) || math.IsInf(i.Weight, 0) {
		return errors.New("registry: invalid service, endpoint or weight")
	}
	return nil
}

// Registrar publishes instances owned by this process.
type Registrar interface {
	Register(context.Context, Instance) error
	Deregister(context.Context, Instance) error
}

// Discovery supplies snapshots. Watch includes an initial snapshot, even if empty.
type Discovery interface {
	Resolve(context.Context, string) ([]Instance, error)
	Watch(context.Context, string) (Watcher, error)
}

// Watcher has one reader. Close must unblock Next and release the subscription.
// A Next error terminates the watch. The owner always calls Close.
type Watcher interface {
	Next(context.Context) ([]Instance, error)
	Close() error
}

// Registry supports both publishing and observing services.
type Registry interface {
	Registrar
	Discovery
}

func clone(items []Instance) []Instance {
	out := make([]Instance, len(items))
	for j, i := range items {
		i.Metadata = maps.Clone(i.Metadata)
		out[j] = i
	}
	return out
}
