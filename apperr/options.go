package apperr

import "maps"

// Option configures a new application error. Later options take precedence.
type Option func(*options)

type options struct {
	code   string
	detail any
	params map[string]any
}

// WithCode assigns a stable, case-sensitive business code. Use a constant,
// never request data. An empty string clears the code.
func WithCode(code string) Option {
	return func(o *options) { o.code = code }
}

// WithDetail attaches reviewed public metadata to an application error.
// Use an immutable, serializable value. Never pass a cause or raw request.
func WithDetail(detail any) Option {
	return func(o *options) { o.detail = detail }
}

// WithParams specifies public translation arguments separately from detail.
// Pass only reviewed scalar values such as a configured limit.
func WithParams(params map[string]any) Option {
	return func(o *options) { o.params = maps.Clone(params) }
}
