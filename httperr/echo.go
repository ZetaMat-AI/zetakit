// Package httperr translates application errors into HTTP responses for Echo v5.
package httperr

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/labstack/echo/v5"

	"github.com/ZetaMat-AI/zetakit/apperr"
)

// Option configures EchoHandler. Later options take precedence.
type Option func(*options)

type options struct {
	challenge string
}

// WithChallenge sets WWW-Authenticate for unauthenticated application errors.
// An empty value leaves the header untouched.
func WithChallenge(value string) Option {
	return func(o *options) { o.challenge = value }
}

// EchoHandler writes a public code and message for application errors.
// Without a business code it uses the error kind. Echo handles native route
// errors, HEAD requests and responses that have already been committed.
func EchoHandler(opts ...Option) echo.HTTPErrorHandler {
	var cfg options
	for _, apply := range opts {
		if apply != nil {
			apply(&cfg)
		}
	}
	write := echo.DefaultHTTPErrorHandler(false)
	return func(c *echo.Context, err error) {
		kind, message := apperr.Classify(err)
		app, ok := errors.AsType[*apperr.Error](err)
		if !ok && kind == apperr.Internal && echo.StatusCode(err) != 0 {
			// Preserve native routing errors such as 404 and 405.
			write(c, err)
			return
		}
		code := string(kind)
		if kind != apperr.Internal && app != nil && app.Code() != "" {
			code = app.Code()
		}
		if kind == apperr.Unauthenticated && cfg.challenge != "" {
			c.Response().Header().Set("WWW-Authenticate", cfg.challenge)
		}
		write(c, httpError{status: httpStatus(kind), Code: code, Message: message})
	}
}

// Only the public fields reach Echo's JSON encoder.
type httpError struct {
	status  int
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e httpError) Error() string   { return e.Message }
func (e httpError) StatusCode() int { return e.status }

func (e httpError) MarshalJSON() ([]byte, error) {
	type body httpError
	return json.Marshal(body(e))
}

// Match the HTTP status used by Connect JSON for each application kind.
func httpStatus(kind apperr.Kind) int {
	const statusClientClosedRequest = 499
	switch kind {
	case apperr.InvalidArgument, apperr.FailedPrecondition:
		return http.StatusBadRequest
	case apperr.Unauthenticated:
		return http.StatusUnauthorized
	case apperr.PermissionDenied:
		return http.StatusForbidden
	case apperr.NotFound:
		return http.StatusNotFound
	case apperr.AlreadyExists, apperr.Aborted:
		return http.StatusConflict
	case apperr.ResourceExhausted:
		return http.StatusTooManyRequests
	case apperr.Unavailable:
		return http.StatusServiceUnavailable
	case apperr.DeadlineExceeded:
		return http.StatusGatewayTimeout
	case apperr.Canceled:
		return statusClientClosedRequest
	default:
		return http.StatusInternalServerError
	}
}
