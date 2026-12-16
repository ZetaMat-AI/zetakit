package httpserver

import (
	"crypto/tls"
	"time"
)

// Option configures New. Later settings take precedence.
type Option func(*options)

type options struct {
	addr                      string
	header, read, write, idle time.Duration
	http2                     bool
	tlsEnabled                bool
	tls                       *tls.Config
	onError                   func(error)
}

// WithAddr sets the TCP listen address. Use port 0 to allocate a free port.
func WithAddr(addr string) Option { return func(o *options) { o.addr = addr } }

// WithHTTP2 enables HTTP/2 alongside HTTP/1.1. Without TLS this enables h2c.
func WithHTTP2() Option { return func(o *options) { o.http2 = true } }

// WithTLSConfig enables TLS using a snapshot of cfg. The caller must not mutate
// the certificates or other referenced data after configuring the server.
func WithTLSConfig(cfg *tls.Config) Option {
	return func(o *options) {
		o.tlsEnabled = true
		o.tls = cfg
	}
}

func (o options) hasCertificate() bool {
	if o.tls == nil {
		return false
	}
	return len(o.tls.Certificates) > 0 || o.tls.GetCertificate != nil || o.tls.GetConfigForClient != nil
}

// WithReadHeaderTimeout sets the header deadline. Zero follows ReadTimeout.
func WithReadHeaderTimeout(d time.Duration) Option { return func(o *options) { o.header = d } }

// WithReadTimeout sets the deadline for reading a request, including its body.
func WithReadTimeout(d time.Duration) Option { return func(o *options) { o.read = d } }

// WithWriteTimeout sets the response write timeout. Zero disables it.
func WithWriteTimeout(d time.Duration) Option { return func(o *options) { o.write = d } }

// WithIdleTimeout sets the keep-alive idle timeout. Zero follows ReadTimeout.
func WithIdleTimeout(d time.Duration) Option { return func(o *options) { o.idle = d } }

// WithErrorHandler handles an unexpected serving failure on the serving goroutine.
// The callback must return promptly and must not call Shutdown synchronously.
// Without a handler, Shutdown returns the serving error.
func WithErrorHandler(fn func(error)) Option { return func(o *options) { o.onError = fn } }
