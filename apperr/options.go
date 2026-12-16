package apperr

// Option configures a new application error. Later options take precedence.
type Option func(*options)

type options struct{ code string }

// WithCode assigns a stable, case-sensitive business code. Use a constant,
// never request data. An empty string clears the code.
func WithCode(code string) Option {
	return func(o *options) { o.code = code }
}
