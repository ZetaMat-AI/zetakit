package messaging

import (
	"context"
	"errors"
	"strings"
	"time"
)

// Relay forwards one topic sequentially. Use a single Run loop per instance.
// The caller owns the store and sender and must close them after Run returns.
type Relay struct {
	store  RelayStore
	sender Sender
	topic  string
	opts   relayOptions
}

// RelayOption configures NewRelay. Later options take priority.
type RelayOption func(*relayOptions)

type relayOptions struct {
	lease         time.Duration
	sendTimeout   time.Duration
	pollInterval  time.Duration
	retryInterval time.Duration
	onError       func(context.Context, error)
}

// WithLease sets how long the relay reserves a claim before redelivery.
func WithLease(d time.Duration) RelayOption {
	return func(o *relayOptions) { o.lease = d }
}

// WithSendTimeout bounds each relay Send call and must be shorter than the lease.
func WithSendTimeout(d time.Duration) RelayOption {
	return func(o *relayOptions) { o.sendTimeout = d }
}

// WithRelayPollInterval sets the delay after finding no eligible claim.
func WithRelayPollInterval(d time.Duration) RelayOption {
	return func(o *relayOptions) { o.pollInterval = d }
}

// WithRetryInterval sets the relay's poll delay after a failure.
func WithRetryInterval(d time.Duration) RelayOption {
	return func(o *relayOptions) { o.retryInterval = d }
}

// WithRelayErrorHandler reports failures synchronously before Run waits to retry.
// A nil handler disables reporting.
func WithRelayErrorHandler(fn func(context.Context, error)) RelayOption {
	return func(o *relayOptions) { o.onError = fn }
}

// NewRelay validates the configuration without starting any goroutines.
// Defaults are a 30s lease, 10s send timeout, 200ms idle poll and 1s retry.
func NewRelay(store RelayStore, sender Sender, topic string, opts ...RelayOption) (*Relay, error) {
	if store == nil || nilSender(sender) {
		return nil, errors.New("messaging: store and sender are required")
	}
	if topic == "" || strings.TrimSpace(topic) != topic {
		return nil, errors.New("messaging: invalid topic")
	}
	cfg := relayOptions{
		pollInterval:  defaultPollInterval,
		retryInterval: time.Second,
		lease:         30 * time.Second,
		sendTimeout:   10 * time.Second,
	}
	if err := applyOptions(&cfg, opts); err != nil {
		return nil, err
	}
	if cfg.pollInterval <= 0 || cfg.retryInterval <= 0 {
		return nil, errors.New("messaging: relay poll and retry intervals must be positive")
	}
	if cfg.sendTimeout <= 0 || cfg.lease <= cfg.sendTimeout {
		return nil, errors.New("messaging: send timeout must be positive and shorter than the lease")
	}
	return &Relay{store: store, sender: sender, topic: topic, opts: cfg}, nil
}

// RelayOne reports whether a message was claimed. Any failure after claiming
// leaves the message eligible for recovery, including an ambiguous acknowledgement.
func (r *Relay) RelayOne(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	claim, err := r.store.Claim(ctx, r.topic, r.opts.lease)
	if err != nil || claim == nil {
		return false, err
	}

	m := claim.Message()
	sendCtx, cancel := context.WithTimeout(ctx, r.opts.sendTimeout)
	defer cancel()
	if err := r.sender.Send(sendCtx, m); err != nil {
		return true, err
	}
	return true, claim.MarkPublished(ctx)
}

// Run blocks until ctx is canceled. It drains available messages immediately,
// waits after empty polls and retries after reporting errors to the optional handler.
func (r *Relay) Run(ctx context.Context) error {
	for {
		claimed, err := r.RelayOne(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil && claimed {
			continue
		}

		delay := r.opts.pollInterval
		if err != nil {
			if r.opts.onError != nil {
				r.opts.onError(ctx, err)
			}
			delay = r.opts.retryInterval
		}
		if err := wait(ctx, delay); err != nil {
			return err
		}
	}
}
