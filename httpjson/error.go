package httpjson

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/labstack/echo/v5"

	"github.com/ZetaMat-AI/zetakit/apperr"
	"github.com/ZetaMat-AI/zetakit/i18n"
)

// Option configures HTTP JSON responses. Later options take precedence.
type Option func(*options)

type options struct {
	challenge  string
	translator i18n.Translator
}

// WithTranslator localizes public messages using the request's Accept-Language.
func WithTranslator(t i18n.Translator) Option {
	return func(o *options) { o.translator = t }
}

// WithChallenge sets WWW-Authenticate for HTTP 401 responses.
// An empty value leaves the header untouched.
func WithChallenge(value string) Option {
	return func(o *options) { o.challenge = value }
}

// EchoHandler installs only the error mapping when JSON successes are handled separately.
func EchoHandler(opts ...Option) echo.HTTPErrorHandler {
	return configure(opts).handler(nil)
}

func configure(opts []Option) options {
	var cfg options
	for _, apply := range opts {
		if apply != nil {
			apply(&cfg)
		}
	}
	return cfg
}

func (cfg options) handler(mapError func(*echo.Context, error) Failure) echo.HTTPErrorHandler {
	if mapError == nil {
		mapError = defaultFailure
	}
	write := echo.DefaultHTTPErrorHandler(false)
	return func(c *echo.Context, err error) {
		if response, _ := echo.UnwrapResponse(c.Response()); response != nil && response.Committed {
			return
		}
		// Only an explicit top-level failure can bypass the application mapper.
		var failure Failure
		switch public := err.(type) {
		case Failure:
			failure = public
		case *Failure:
			if public == nil {
				failure = NewFailure(http.StatusInternalServerError, string(apperr.Internal), "internal error")
				break
			}
			failure = *public
		default:
			failure = mapError(c, err)
		}
		if cfg.challenge != "" && failure.status == http.StatusUnauthorized {
			c.Response().Header().Set("WWW-Authenticate", cfg.challenge)
		}
		if cfg.translator != nil {
			failure = failure.translate(requestContext(c), cfg.translator)
		}
		write(c, failure)
	}
}

func defaultFailure(_ *echo.Context, err error) Failure {
	kind, msg := apperr.Classify(err)
	app, ok := errors.AsType[*apperr.Error](err)
	// Native Echo errors may include private binding errors or request data.
	if !ok && kind == apperr.Internal {
		if status := echo.StatusCode(err); status >= 400 && status < 600 {
			return NewFailure(status, "http_"+strconv.Itoa(status), http.StatusText(status))
		}
	}
	code := string(kind)
	if app == nil || kind == apperr.Internal {
		return NewFailure(httpStatus(kind), code, msg)
	}
	if app.Code() != "" {
		code = app.Code()
	}
	failure := NewFailure(httpStatus(kind), code, msg).WithDetail(app.Detail())
	failure.params = app.Params()
	return failure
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

func (f Failure) translate(ctx context.Context, t i18n.Translator) Failure {
	f.body.Msg = i18n.Message(ctx, t, f.body.Code, f.body.Msg, f.params)
	fields, ok := f.body.Detail.([]apperr.FieldViolation)
	if !ok {
		return f
	}
	out := slices.Clone(fields)
	for i, field := range out {
		key := field.Key
		if key == "" {
			key = "validation." + field.Reason
		}
		out[i].Msg = i18n.Message(ctx, t, key, field.Msg, field.Params)
	}
	f.body.Detail = out
	return f
}
