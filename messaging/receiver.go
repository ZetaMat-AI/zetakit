package messaging

import "context"

// Receiver returns one delivery or (nil, nil) for an empty poll. A non-nil
// error transfers no delivery. An unacknowledged record must remain recoverable.
type Receiver interface {
	Receive(ctx context.Context) (Delivery, error)
}

// Delivery is borrowed until Release. Ack confirms processing. Release must
// free any polling resources even on failure and must never acknowledge.
type Delivery interface {
	Message() Message
	Ack(ctx context.Context) error
	Release()
}
