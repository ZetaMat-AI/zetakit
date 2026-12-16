package messaging

import "slices"

// SenderMiddleware wraps a single send. Return nil from Send only after
// acknowledgement. Copy Headers or Payload before changing either.
type SenderMiddleware func(Sender) Sender

// HandlerMiddleware wraps processing. A nil Handle result permits acknowledgement.
type HandlerMiddleware func(Handler) Handler

func compose[T any, M ~func(T) T](next T, chain []M, isNil func(T) bool) T {
	var zero T
	for _, wrap := range slices.Backward(chain) {
		if wrap == nil {
			return zero
		}
		next = wrap(next)
		if isNil(next) {
			return zero
		}
	}
	return next
}
