package messaging

import (
	"context"
	"time"
)

// Outbox appends a message atomically with its business change. Bind the
// implementation to the current unit of work before calling Append.
type Outbox interface {
	Append(ctx context.Context, message Message) error
}

// RelayStore claims one message. A nil claim with nil error means no work.
// The store must make unacknowledged messages eligible for redelivery
// after the lease expires.
type RelayStore interface {
	Claim(ctx context.Context, topic string, lease time.Duration) (Claim, error)
}

// Claim represents one delivery attempt. MarkPublished must reject stale
// attempts and may only be called after the sender acknowledges the message.
type Claim interface {
	Message() Message
	MarkPublished(ctx context.Context) error
}
