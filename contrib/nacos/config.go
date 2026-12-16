package nacos

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/ZetaMat-AI/zetakit/configcenter"
	"github.com/nacos-group/nacos-sdk-go/v2/clients"
	"github.com/nacos-group/nacos-sdk-go/v2/clients/config_client"
	"github.com/nacos-group/nacos-sdk-go/v2/vo"
)

// Config owns a read-only client for a single Nacos document.
type Config struct {
	sdk              config_client.IConfigClient
	param            vo.ConfigParam
	mu               sync.Mutex
	watching, closed bool
}

var _ configcenter.Source = (*Config)(nil)
var _ configcenter.Notifier = (*Config)(nil)

// ValidateDocument checks identifiers used in SDK cache paths without network I/O.
func ValidateDocument(dataID, group, namespace string) error {
	if strings.TrimSpace(dataID) == "" {
		return errors.New("nacos: missing data ID")
	}
	for _, part := range []string{dataID, group, namespace} {
		if strings.ContainsAny(part, "/\\\x00\r\n") || part == "." || part == ".." || strings.TrimSpace(part) != part {
			return errors.New("nacos: invalid document identifier")
		}
	}
	return nil
}

// NewConfig opens the configuration SDK independently of service discovery.
// Bind the result to a snapshot or close it when done.
func NewConfig(dataID string, opts ...Option) (*Config, error) {
	params, o, err := clientParams(opts)
	if err != nil {
		return nil, err
	}
	if err := ValidateDocument(dataID, o.group, o.namespace); err != nil {
		return nil, err
	}
	params.ClientConfig.DisableUseSnapShot = true
	sdk, err := clients.NewConfigClient(params)
	if err != nil {
		return nil, err
	}
	return &Config{sdk: sdk, param: vo.ConfigParam{DataId: dataID, Group: cmp.Or(o.group, "DEFAULT_GROUP")}}, nil
}

// Load checks cancellation around the SDK's timeout-bounded GetConfig call.
func (c *Config) Load(ctx context.Context) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.closed {
		return nil, errors.New("nacos: config client closed")
	}
	data, err := c.sdk.GetConfig(c.param)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return []byte(data), nil
}

// Watch installs a single change notification. The SDK may deliver callbacks
// concurrently, so the binding serializes the refresh using Load.
func (c *Config) Watch(notify func()) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.watching || notify == nil {
		return errors.New("nacos: invalid config subscription")
	}
	param := c.param
	param.OnChange = func(_, _, _, _ string) { notify() }
	if err := c.sdk.ListenConfig(param); err != nil {
		return err
	}
	c.watching = true
	return nil
}

// Close cancels the listener before stopping the SDK.
func (c *Config) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	var err error
	if c.watching {
		err = c.sdk.CancelListenConfig(c.param)
	}
	c.sdk.CloseClient()
	return err
}
