package messaging

import (
	"context"
	"errors"
	"slices"
)

// Sender returns nil only after the transport acknowledges the message.
type Sender interface {
	Send(ctx context.Context, message Message) error
}

// SenderFunc adapts a function to Sender.
type SenderFunc func(context.Context, Message) error

// Send passes the borrowed message to the function.
func (fn SenderFunc) Send(ctx context.Context, msg Message) error {
	return fn(ctx, msg)
}

// SenderOption configures the sender returned by NewSender.
type SenderOption func(*senderOptions)

type senderOptions struct {
	middleware []SenderMiddleware
}

// WithSenderMiddleware appends wrappers in registration order.
// WithSenderMiddleware(a, b) builds a(b(sender)).
func WithSenderMiddleware(chain ...SenderMiddleware) SenderOption {
	chain = slices.Clone(chain)
	return func(o *senderOptions) { o.middleware = append(o.middleware, chain...) }
}

// NewSender wraps a transport once for direct sends or use by a Relay.
// Without middleware it returns the transport itself. The caller owns its lifetime.
func NewSender(transport Sender, opts ...SenderOption) (Sender, error) {
	if nilSender(transport) {
		return nil, errors.New("messaging: sender required")
	}
	var cfg senderOptions
	if err := applyOptions(&cfg, opts); err != nil {
		return nil, err
	}
	sender := compose(transport, cfg.middleware, nilSender)
	if sender == nil {
		return nil, errors.New("messaging: nil middleware or sender")
	}
	return sender, nil
}

func nilSender(sender Sender) bool {
	fn, ok := sender.(SenderFunc)
	return sender == nil || (ok && fn == nil)
}
