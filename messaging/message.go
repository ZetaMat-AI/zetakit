// Package messaging provides storage-independent messaging contracts, publishing and consumption.
// Implementations own transaction binding, deduplication and claim recovery.
package messaging

import "errors"

// MessageIDHeader is reserved for transports that carry the ID in a header.
const MessageIDHeader = "message-id"

// Message is shared by senders, stores and handlers. Keep the ID stable across
// retries. Legacy deliveries may omit it. Headers and Payload are borrowed
// read-only data. A nil Headers map means no custom headers.
type Message struct {
	ID      string
	Topic   string
	Key     string
	Headers map[string]string
	Payload []byte
}

// Validate checks the envelope before enqueueing or sending. Adapters can
// require additional fields, such as a stable ID for an outbox.
func (m Message) Validate() error {
	if m.Topic == "" {
		return errors.New("messaging: topic required")
	}
	if _, reserved := m.Headers[MessageIDHeader]; reserved {
		return errors.New("messaging: set ID instead of the reserved message-id header")
	}
	return nil
}
