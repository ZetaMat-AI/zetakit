// Package connectclient builds reusable in-process and remote gRPC clients.
package connectclient

import (
	"fmt"
	"net/http"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectinprocess"
)

// Client owns a single transport. Pass Connect to generated client constructors.
// Share it across calls and close idle connections when the owner stops.
type Client struct {
	Connect *connect.Client
	pool    *http.Transport
}

// NewRemote builds a gRPC client with a dedicated HTTP/2 connection pool.
// It validates the endpoint and options without opening a connection.
func NewRemote(endpoint string, opts ...Option) (*Client, error) {
	origin, _, err := ParseEndpoint(endpoint)
	if err != nil {
		return nil, err
	}
	var cfg options
	if err := cfg.apply(opts); err != nil {
		return nil, err
	}
	if cfg.strategy != "" {
		return nil, fmt.Errorf("%w: balancing requires discovery", ErrInvalidOption)
	}
	if cfg.tlsConfig != nil && origin.Scheme != "https" {
		return nil, fmt.Errorf("%w: TLS configuration requires HTTPS", ErrInvalidOption)
	}
	return newRemote(origin, cfg), nil
}

// NewInProcess borrows a registered server without taking ownership.
// Only WithInterceptors applies. Deadlines come from the caller's context.
func NewInProcess(server *connect.Server, opts ...Option) (*Client, error) {
	if server == nil {
		return nil, ErrNilServer
	}
	var cfg options
	if err := cfg.apply(opts); err != nil {
		return nil, err
	}
	if cfg.remoteOptions != (remoteOptions{}) {
		return nil, fmt.Errorf("%w: in-process clients only support interceptors", ErrInvalidOption)
	}
	wire := connectinprocess.New(server)
	return &Client{Connect: connect.NewClient(wire, cfg.interceptors...)}, nil
}

// CloseIdleConnections releases idle HTTP connections without cancelling active calls.
// It is safe to call repeatedly and has no effect on a borrowed in-process server.
func (c *Client) CloseIdleConnections() {
	if c.pool != nil {
		c.pool.CloseIdleConnections()
	}
}
