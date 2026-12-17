// Package apperr classifies application failures and preserves their causes.
package apperr

import (
	"errors"
	"maps"
)

// Error separates a reviewed public message from a local cause.
type Error struct {
	kind    Kind
	code    string
	message string
	detail  any
	params  map[string]any
	cause   error
}

var _ error = (*Error)(nil)

// New creates a reusable sentinel. Use constant public text, never request data.
func New(kind Kind, message string, opts ...Option) *Error {
	var cfg options
	for _, apply := range opts {
		if apply != nil {
			apply(&cfg)
		}
	}
	return &Error{kind: kind, code: cfg.code, message: message, detail: cfg.detail, params: cfg.params}
}

// Wrap attaches a cause without mutating the sentinel. A nil cause returns nil.
func (e *Error) Wrap(cause error) error {
	if cause == nil {
		return nil
	}
	wrapped := *e
	wrapped.cause = errors.Join(e, cause)
	return &wrapped
}

// Error omits the cause, which may contain credentials or driver details.
func (e *Error) Error() string { return e.message }

// Unwrap exposes the original sentinel and cause for errors.Is and errors.As.
func (e *Error) Unwrap() error { return e.cause }

// Kind returns the declared category. Use Classify at public boundaries.
func (e *Error) Kind() Kind { return e.kind }

// Code returns the business code, or an empty string for an uncoded error.
func (e *Error) Code() string { return e.code }

// Message returns the application message without the wrapped cause.
func (e *Error) Message() string { return e.message }

// Detail returns only metadata explicitly assigned to this error.
func (e *Error) Detail() any { return e.detail }

// Params returns a copy of the public translation arguments.
func (e *Error) Params() map[string]any { return maps.Clone(e.params) }

// IsCode matches the first application error in the chain, not a hidden cause.
// Empty codes never match.
func IsCode(err error, code string) bool {
	if code == "" {
		return false
	}
	e, ok := errors.AsType[*Error](err)
	return ok && e != nil && e.code == code
}
