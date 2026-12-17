// Package httpjson provides typed JSON responses for HTTP handlers.
package httpjson

import "encoding/json"

// Result always includes data. A nil Detail is omitted.
type Result[T any] struct {
	Code   string `json:"code"`
	Msg    string `json:"msg"`
	Data   T      `json:"data"`
	Detail any    `json:"detail,omitempty"`
}

// New constructs a response with the inferred payload type.
func New[T any](code, msg string, data T) Result[T] {
	return Result[T]{Code: code, Msg: msg, Data: data}
}

// Mark all instantiations, including Result[*T], for the Echo serializer.
func (Result[T]) isResult() {}

// Failure carries an HTTP status independently of the public JSON body.
// Return it to Echo's default error handler. Only use public codes and messages.
type Failure struct {
	status int
	body   Result[any]
	params map[string]any
}

// NewFailure produces a response with null data. The status must be a valid HTTP status.
func NewFailure(status int, code, msg string) Failure {
	return Failure{status: status, body: New[any](code, msg, nil)}
}

// WithDetail returns a copy with explicit public metadata for the caller.
func (f Failure) WithDetail(detail any) Failure {
	f.body.Detail = detail
	return f
}

func (f Failure) Error() string                { return f.body.Msg }
func (f Failure) StatusCode() int              { return f.status }
func (f Failure) MarshalJSON() ([]byte, error) { return json.Marshal(f.body) }
func (Failure) isResult()                      {}
