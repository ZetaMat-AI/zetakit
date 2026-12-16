package connectclient

import (
	"crypto/tls"
	"fmt"
	"slices"
	"time"

	"connectrpc.com/connect/v2"
)

// DefaultTimeout bounds remote requests when WithTimeout is omitted.
const DefaultTimeout = 3 * time.Second

// Option configures one client at construction.
type Option func(*options) error

type options struct {
	remoteOptions
	interceptors []connect.ClientInterceptor
}

type remoteOptions struct {
	timeout         time.Duration
	dialTimeout     time.Duration
	idleConnTimeout time.Duration
	maxIdleConns    int
	tlsConfig       *tls.Config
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

// WithTimeout sets the remote request timeout. Earlier context deadlines still apply.
func WithTimeout(timeout time.Duration) Option {
	return func(o *options) error {
		if timeout <= 0 {
			return fmt.Errorf("%w: timeout must be positive", ErrInvalidOption)
		}
		o.timeout = timeout
		return nil
	}
}

// WithDialTimeout bounds connection establishment. It defaults to the request timeout.
func WithDialTimeout(timeout time.Duration) Option {
	return func(o *options) error {
		if timeout <= 0 {
			return fmt.Errorf("%w: dial timeout must be positive", ErrInvalidOption)
		}
		o.dialTimeout = timeout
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
