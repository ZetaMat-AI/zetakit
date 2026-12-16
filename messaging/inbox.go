package messaging

import "context"

// Inbox records a receipt in the same unit of work as the consumer's effect.
// Record returns false for a duplicate. On failure roll back both writes.
type Inbox interface {
	Record(ctx context.Context, subscriber, eventID string) (bool, error)
}
