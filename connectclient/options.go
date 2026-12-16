package connectclient

import (
	"crypto/tls"
	"fmt"
	"slices"
	"time"

	"connectrpc.com/connect/v2"
)

const (
	// DefaultUnaryTimeout bounds a remote unary RPC.
	DefaultUnaryTimeout = 3 * time.Second
	// DefaultTimeout is the original name for DefaultUnaryTimeout.
	DefaultTimeout             = DefaultUnaryTimeout
	defaultDialTimeout         = 3 * time.Second
	defaultTLSHandshakeTimeout = 5 * time.Second
)

// Option configures one client at construction.
type Option func(*options) error

type options struct {
	remoteOptions
	interceptors []connect.ClientInterceptor
}

type remoteOptions struct {
	strategy            string
	unaryTimeout        time.Duration
	streamTimeout       time.Duration
	dialTimeout         time.Duration
	tlsHandshakeTimeout time.Duration
	idleConnTimeout     time.Duration
	maxIdleConns        int
	tlsConfig           *tls.Config
}

func (o *options) apply(opts []Option) error {
	for _, apply := range opts {
		if apply == nil {
			return fmt.Errorf("%w: nil option", ErrInvalidOption)
		}
		if err := apply(o); err != nil {
			return err
		}
	}
	return nil
}

// WithTimeout explicitly limits both unary and streaming RPCs.
// Use WithUnaryTimeout to leave long-lived streams under caller control.
func WithTimeout(timeout time.Duration) Option {
	return func(o *options) error {
		if err := WithUnaryTimeout(timeout)(o); err != nil {
			return err
		}
		o.streamTimeout = timeout
		return nil
	}
}

// WithUnaryTimeout limits remote unary RPCs. The default is three seconds.
func WithUnaryTimeout(timeout time.Duration) Option {
	return func(o *options) error {
		if timeout <= 0 {
			return fmt.Errorf("%w: unary timeout must be positive", ErrInvalidOption)
		}
		o.unaryTimeout = timeout
		return nil
	}
}

// WithStreamTimeout limits the entire lifetime of a remote streaming RPC.
// Zero (the default) leaves the deadline to the caller's context.
func WithStreamTimeout(timeout time.Duration) Option {
	return func(o *options) error {
		if timeout < 0 {
			return fmt.Errorf("%w: stream timeout must not be negative", ErrInvalidOption)
		}
		o.streamTimeout = timeout
		return nil
	}
}

// WithDialTimeout bounds TCP connection establishment. It defaults to three seconds.
func WithDialTimeout(timeout time.Duration) Option {
	return func(o *options) error {
		if timeout <= 0 {
			return fmt.Errorf("%w: dial timeout must be positive", ErrInvalidOption)
		}
		o.dialTimeout = timeout
		return nil
	}
}

// WithTLSHandshakeTimeout bounds the TLS handshake. It defaults to five seconds.
func WithTLSHandshakeTimeout(timeout time.Duration) Option {
	return func(o *options) error {
		if timeout <= 0 {
			return fmt.Errorf("%w: TLS handshake timeout must be positive", ErrInvalidOption)
		}
		o.tlsHandshakeTimeout = timeout
		return nil
	}
}

// WithIdleConnTimeout limits how long an unused remote connection stays open.
func WithIdleConnTimeout(timeout time.Duration) Option {
	return func(o *options) error {
		if timeout <= 0 {
			return fmt.Errorf("%w: idle connection timeout must be positive", ErrInvalidOption)
		}
		o.idleConnTimeout = timeout
		return nil
	}
}

// WithMaxIdleConns limits idle connections for this client's single origin.
func WithMaxIdleConns(limit int) Option {
	return func(o *options) error {
		if limit <= 0 {
			return fmt.Errorf("%w: maximum idle connections must be positive", ErrInvalidOption)
		}
		o.maxIdleConns = limit
		return nil
	}
}

// WithTLSConfig supplies an HTTPS client configuration. The client takes a shallow
// clone at construction. Treat referenced keys, certificates and pools as immutable.
func WithTLSConfig(cfg *tls.Config) Option {
	return func(o *options) error {
		if cfg == nil {
			return fmt.Errorf("%w: nil TLS configuration", ErrInvalidOption)
		}
		o.tlsConfig = cfg.Clone()
		return nil
	}
}

// WithInterceptors appends interceptors in call order, outermost first.
// Both remote and in-process clients support this option.
func WithInterceptors(chain ...connect.ClientInterceptor) Option {
	chain = slices.Clone(chain)
	return func(o *options) error {
		for _, intercept := range chain {
			if intercept == nil {
				return fmt.Errorf("%w: nil interceptor", ErrInvalidOption)
			}
		}
		o.interceptors = append(o.interceptors, chain...)
		return nil
	}
}
