package registry

import (
	"cmp"
	"context"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
)

// DNS resolves full SRV names such as _grpc._tcp.inventory.default.svc.cluster.local.
// The zero value uses the system resolver and refreshes every 30 seconds.
type DNS struct {
	Resolver *net.Resolver
	Interval time.Duration
}

var _ Discovery = DNS{}

// Resolve returns HTTPS origins for the lowest available SRV priority.
func (d DNS) Resolve(ctx context.Context, name string) ([]Instance, error) {
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("registry: empty SRV name")
	}
	resolver := cmp.Or(d.Resolver, net.DefaultResolver)
	_, records, err := resolver.LookupSRV(ctx, "", "", name)
	if e, ok := errors.AsType[*net.DNSError](err); ok && e.IsNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return srvInstances(name, records), nil
}

func srvInstances(name string, records []*net.SRV) []Instance {
	var result []Instance
	var priority uint16
	for _, rr := range records {
		host := strings.TrimSuffix(rr.Target, ".")
		if host == "" || rr.Port == 0 {
			continue
		}
		if len(result) == 0 || rr.Priority < priority {
			priority = rr.Priority
			result = nil
		}
		if rr.Priority != priority {
			continue
		}
		endpoint := "https://" + net.JoinHostPort(host, strconv.Itoa(int(rr.Port)))
		result = append(result, Instance{Name: name, Endpoint: endpoint, Weight: float64(rr.Weight)})
	}
	slices.SortFunc(result, func(a, b Instance) int { return strings.Compare(a.Endpoint, b.Endpoint) })
	return result
}

// Watch refreshes in the background. A failed refresh clears stale addresses.
func (d DNS) Watch(ctx context.Context, name string) (Watcher, error) {
	if d.Interval < 0 {
		return nil, errors.New("registry: negative DNS refresh interval")
	}
	initial, err := d.Resolve(ctx, name)
	if err != nil {
		return nil, err
	}
	life, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	sub := NewSubscription(func() error { cancel(); <-done; return nil })
	sub.Update(initial)
	go func() {
		defer close(done)
		interval := cmp.Or(d.Interval, 30*time.Second)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-life.Done():
				return
			case <-ticker.C:
				next, err := d.Resolve(life, name)
				if err != nil {
					next = nil
				}
				if slices.EqualFunc(initial, next, func(a, b Instance) bool { return a.Endpoint == b.Endpoint && a.Weight == b.Weight }) {
					continue
				}
				sub.Update(next)
				initial = next
			}
		}
	}()
	return sub, nil
}
