package messaging

import (
	"context"
	"errors"
	"slices"
	"time"
)

// Consumer processes one delivery at a time. Use one loop per receiver.
// The caller owns the receiver and must close it after the loop returns.
type Consumer struct {
	receiver Receiver
	handler  Handler
	opts     consumerOptions
}

// ConsumerOption configures NewConsumer. Later scalar options take priority.
type ConsumerOption func(*consumerOptions)

type consumerOptions struct {
	middleware    []HandlerMiddleware
	handleTimeout time.Duration
	ackTimeout    time.Duration
	pollInterval  time.Duration
	onError       func(context.Context, error)
}

// WithHandlerMiddleware appends wrappers in registration order.
// WithHandlerMiddleware(a, b) builds a(b(handler)) outside the per-call timeout.
func WithHandlerMiddleware(chain ...HandlerMiddleware) ConsumerOption {
	chain = slices.Clone(chain)
	return func(o *consumerOptions) { o.middleware = append(o.middleware, chain...) }
}

// WithHandleTimeout bounds each call to the underlying handler, excluding middleware.
func WithHandleTimeout(d time.Duration) ConsumerOption {
	return func(o *consumerOptions) { o.handleTimeout = d }
}

// WithAckTimeout bounds the acknowledgement after successful processing.
func WithAckTimeout(d time.Duration) ConsumerOption {
	return func(o *consumerOptions) { o.ackTimeout = d }
}

// WithConsumerPollInterval sets the delay after receiving no delivery.
func WithConsumerPollInterval(d time.Duration) ConsumerOption {
	return func(o *consumerOptions) { o.pollInterval = d }
}

// WithConsumerErrorHandler reports terminal failures synchronously in Run.
// A nil handler disables reporting.
func WithConsumerErrorHandler(fn func(context.Context, error)) ConsumerOption {
	return func(o *consumerOptions) { o.onError = fn }
}

// NewConsumer starts no goroutines. By default each handler call gets
// 10s, acknowledgements get 5s and empty polls wait 200ms.
func NewConsumer(receiver Receiver, handler Handler, opts ...ConsumerOption) (*Consumer, error) {
	if receiver == nil || nilHandler(handler) {
		return nil, errors.New("messaging: receiver and handler are required")
	}
	cfg := consumerOptions{
		pollInterval:  defaultPollInterval,
		handleTimeout: 10 * time.Second,
		ackTimeout:    5 * time.Second,
	}
	if err := applyOptions(&cfg, opts); err != nil {
		return nil, err
	}
	if cfg.pollInterval <= 0 || cfg.handleTimeout <= 0 || cfg.ackTimeout <= 0 {
		return nil, errors.New("messaging: consumer poll interval and timeouts must be positive")
	}
	handler = compose(withHandleTimeout(handler, cfg.handleTimeout), cfg.middleware, nilHandler)
	if handler == nil {
		return nil, errors.New("messaging: nil middleware or handler")
	}
	return &Consumer{receiver: receiver, handler: handler, opts: cfg}, nil
}

// ConsumeOne reports whether a delivery was received. A failed handler is
// never acknowledged. On error stop polling and follow the receiver's
// recovery procedure. A failed acknowledgement may cause redelivery.
func (c *Consumer) ConsumeOne(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	delivery, err := c.receiver.Receive(ctx)
	if err != nil || delivery == nil {
		return false, err
	}
	defer delivery.Release()

	if err := ctx.Err(); err != nil {
		return true, err
	}
	if err := c.handler.Handle(ctx, delivery.Message()); err != nil {
		return true, err
	}
	if err := ctx.Err(); err != nil {
		return true, err
	}
	ackCtx, cancel := context.WithTimeout(ctx, c.opts.ackTimeout)
	defer cancel()
	return true, delivery.Ack(ackCtx)
}

// Apply the deadline inside the chain so each invocation gets its own budget.
func withHandleTimeout(next Handler, timeout time.Duration) Handler {
	return HandlerFunc(func(ctx context.Context, msg Message) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		if err := next.Handle(ctx, msg); err != nil {
			return err
		}
		return ctx.Err()
	})
}

// Run drains available deliveries until cancellation or the first receive,
// processing or acknowledgement failure. Middleware wraps processing only.
func (c *Consumer) Run(ctx context.Context) error {
	for {
		received, err := c.ConsumeOne(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if c.opts.onError != nil {
				c.opts.onError(ctx, err)
			}
			return err
		}
		if received {
			continue
		}
		if err := wait(ctx, c.opts.pollInterval); err != nil {
			return err
		}
	}
}
