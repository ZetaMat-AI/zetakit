// Package nacos connects the ZetaKit registry and configcenter packages to Nacos.
package nacos

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"net"
	"strconv"
	"sync"

	"github.com/ZetaMat-AI/zetakit/connectclient"
	"github.com/ZetaMat-AI/zetakit/registry"
	"github.com/nacos-group/nacos-sdk-go/v2/clients"
	"github.com/nacos-group/nacos-sdk-go/v2/clients/naming_client"
	"github.com/nacos-group/nacos-sdk-go/v2/model"
	"github.com/nacos-group/nacos-sdk-go/v2/vo"
)

const schemeKey = "zetakit.scheme"

// Client owns one SDK naming client shared by all services in a process.
type Client struct {
	sdk            naming_client.INamingClient
	group, cluster string
}

var _ registry.Registry = (*Client)(nil)

// New connects to the configured Nacos servers. Call Close after stopping watches.
func New(opts ...Option) (*Client, error) {
	params, o, err := clientParams(opts)
	if err != nil {
		return nil, err
	}
	sdk, err := clients.NewNamingClient(params)
	if err != nil {
		return nil, err
	}
	return &Client{sdk: sdk, group: cmp.Or(o.group, "DEFAULT_GROUP"), cluster: cmp.Or(o.cluster, "DEFAULT")}, nil
}

// Close releases the naming connection and SDK workers.
func (c *Client) Close() { c.sdk.CloseClient() }

// Register publishes an ephemeral, healthy instance.
func (c *Client) Register(ctx context.Context, i registry.Instance) error {
	return c.publish(ctx, i, true)
}

// Deregister removes the same IP, port, group, cluster and service.
func (c *Client) Deregister(ctx context.Context, i registry.Instance) error {
	return c.publish(ctx, i, false)
}

func (c *Client) publish(ctx context.Context, i registry.Instance, add bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := i.Validate(); err != nil {
		return err
	}
	u, port, err := connectclient.ParseEndpoint(i.Endpoint)
	if err != nil {
		return err
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil || ip.IsUnspecified() {
		return errors.New("nacos: advertise a concrete IP")
	}
	var ok bool
	if add {
		metadata := maps.Clone(i.Metadata)
		if metadata == nil {
			metadata = map[string]string{}
		}
		metadata[schemeKey] = u.Scheme
		ok, err = c.sdk.RegisterInstance(vo.RegisterInstanceParam{
			Ip: ip.String(), Port: uint64(port), ServiceName: i.Name, GroupName: c.group, ClusterName: c.cluster,
			Enable: true, Healthy: true, Ephemeral: true, Weight: cmp.Or(i.Weight, 1), Metadata: metadata,
		})
	} else {
		ok, err = c.sdk.DeregisterInstance(vo.DeregisterInstanceParam{
			Ip: ip.String(), Port: uint64(port), ServiceName: i.Name, GroupName: c.group, Cluster: c.cluster, Ephemeral: true,
		})
	}
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("nacos: instance operation rejected")
	}
	return nil
}

func instances(name string, hosts []model.Instance) []registry.Instance {
	result := make([]registry.Instance, 0, len(hosts))
	for _, host := range hosts {
		ip := net.ParseIP(host.Ip)
		if !host.Healthy || !host.Enable || host.Weight <= 0 || ip == nil || ip.IsUnspecified() || host.Port == 0 || host.Port > 65535 {
			continue
		}
		scheme := cmp.Or(host.Metadata[schemeKey], "https")
		if scheme != "https" && !(scheme == "http" && ip.IsLoopback()) {
			continue
		}
		endpoint := scheme + "://" + net.JoinHostPort(ip.String(), strconv.FormatUint(host.Port, 10))
		result = append(result, registry.Instance{ID: host.InstanceId, Name: name, Endpoint: endpoint, Weight: host.Weight, Metadata: maps.Clone(host.Metadata)})
	}
	return result
}

// Resolve filters disabled, unhealthy and zero-weight instances.
func (c *Client) Resolve(ctx context.Context, name string) ([]registry.Instance, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	hosts, err := c.sdk.SelectAllInstances(vo.SelectAllInstancesParam{ServiceName: name, GroupName: c.group, Clusters: []string{c.cluster}})
	if err != nil {
		return nil, err
	}
	return instances(name, hosts), ctx.Err()
}

// Watch subscribes before reading the first snapshot so concurrent changes aren't lost.
func (c *Client) Watch(ctx context.Context, name string) (registry.Watcher, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	param := &vo.SubscribeParam{ServiceName: name, GroupName: c.group, Clusters: []string{c.cluster}}
	sub := registry.NewSubscription(func() error { return c.sdk.Unsubscribe(param) })
	var mu sync.Mutex
	var pushed bool
	param.SubscribeCallback = func(hosts []model.Instance, err error) {
		if err != nil {
			hosts = nil
		}
		mu.Lock()
		defer mu.Unlock()
		pushed = true
		sub.Update(instances(name, hosts))
	}
	if err := c.sdk.Subscribe(param); err != nil {
		return nil, errors.Join(err, sub.Close())
	}
	initial, err := c.Resolve(ctx, name)
	if err != nil {
		return nil, errors.Join(err, sub.Close())
	}
	mu.Lock()
	defer mu.Unlock()
	if !pushed {
		sub.Update(initial)
	}
	return sub, nil
}
