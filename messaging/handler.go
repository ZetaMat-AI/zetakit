package messaging

import "context"

// Handler returns nil after committing the effect. Treat the payload as
// read-only and tolerate redelivery. Respect cancellation and deadlines.
type Handler interface {
	Handle(ctx context.Context, message Message) error
}

// HandlerFunc adapts a function to Handler.
type HandlerFunc func(context.Context, Message) error

// Handle passes the borrowed message to the function.
func (fn HandlerFunc) Handle(ctx context.Context, msg Message) error {
	return fn(ctx, msg)
}

func nilHandler(handler Handler) bool {
	fn, ok := handler.(HandlerFunc)
	return handler == nil || (ok && fn == nil)
}
