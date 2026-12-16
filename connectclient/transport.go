package connectclient

import (
	"cmp"
	"net"
	"net/http"
	"net/url"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
)

const defaultIdleConnTimeout = 90 * time.Second

func newRemote(origin *url.URL, cfg options) *Client {
	var protocols http.Protocols
	if origin.Scheme == "https" {
		protocols.SetHTTP2(true)
	} else {
		protocols.SetUnencryptedHTTP2(true)
	}

	dialer := &net.Dialer{Timeout: cmp.Or(cfg.dialTimeout, defaultDialTimeout)}
	limit := cmp.Or(cfg.maxIdleConns, http.DefaultMaxIdleConnsPerHost)
	pool := &http.Transport{
		Protocols:           &protocols,
		DialContext:         dialer.DialContext,
		TLSClientConfig:     cfg.tlsConfig,
		TLSHandshakeTimeout: cmp.Or(cfg.tlsHandshakeTimeout, defaultTLSHandshakeTimeout),
		IdleConnTimeout:     cmp.Or(cfg.idleConnTimeout, defaultIdleConnTimeout),
		MaxIdleConns:        limit,
		MaxIdleConnsPerHost: limit,
	}
	client := &http.Client{
		Transport:     pool,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	wire := connecthttp.NewTransport(client, origin.String(), connecthttp.WithGRPC())
	timeout := rpcTimeout(cmp.Or(cfg.unaryTimeout, DefaultUnaryTimeout), cfg.streamTimeout)
	chain := append([]connect.ClientInterceptor{timeout}, cfg.interceptors...)
	return &Client{Connect: connect.NewClient(wire, chain...), pool: pool}
}
