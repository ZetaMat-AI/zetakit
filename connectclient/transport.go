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

	timeout := cmp.Or(cfg.timeout, DefaultTimeout)
	dialer := &net.Dialer{Timeout: cmp.Or(cfg.dialTimeout, timeout)}
	limit := cmp.Or(cfg.maxIdleConns, http.DefaultMaxIdleConnsPerHost)
	pool := &http.Transport{
		Protocols:           &protocols,
		DialContext:         dialer.DialContext,
		TLSClientConfig:     cfg.tlsConfig,
		IdleConnTimeout:     cmp.Or(cfg.idleConnTimeout, defaultIdleConnTimeout),
		MaxIdleConns:        limit,
		MaxIdleConnsPerHost: limit,
	}
	client := &http.Client{
		Transport:     pool,
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	wire := connecthttp.NewTransport(client, origin.String(), connecthttp.WithGRPC())
	return &Client{Connect: connect.NewClient(wire, cfg.interceptors...), pool: pool}
}
