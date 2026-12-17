package httpjson

import (
	"context"
	"reflect"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/ZetaMat-AI/zetakit/i18n"
)

type serializer struct {
	echo.DefaultJSONSerializer
	code       string
	msg        string
	translator i18n.Translator
}

// ConfigureEcho wraps ordinary JSON responses. A nil mapError uses the
// built-in application and routing error mapping. Request decoding is unchanged.
func ConfigureEcho(cfg *echo.Config, successCode, successMsg string, mapError func(*echo.Context, error) Failure, opts ...Option) {
	o := configure(opts)
	cfg.JSONSerializer = serializer{code: successCode, msg: successMsg, translator: o.translator}
	cfg.HTTPErrorHandler = o.handler(mapError)
}

func (s serializer) Serialize(c *echo.Context, value any, indent string) error {
	if _, wrapped := value.(interface{ isResult() }); !wrapped {
		value = New(s.code, s.msg, value)
	}
	// Failures are localized in the error handler, including HEAD requests.
	if response, ok := value.(localizable); ok && s.translator != nil {
		// A typed nil *Result must retain encoding/json's null semantics.
		v := reflect.ValueOf(response)
		if v.Kind() != reflect.Pointer || !v.IsNil() {
			value = response.localized(requestContext(c), s.translator)
		}
	}
	return s.DefaultJSONSerializer.Serialize(c, value, indent)
}

func requestContext(c *echo.Context) context.Context {
	c.Response().Header().Add("Vary", "Accept-Language")
	r := c.Request()
	return i18n.WithAcceptLanguage(r.Context(), strings.Join(r.Header.Values("Accept-Language"), ","))
}

type localizable interface {
	localized(context.Context, i18n.Translator) any
}

func (r Result[T]) localized(ctx context.Context, t i18n.Translator) any {
	r.Msg = i18n.Message(ctx, t, r.Code, r.Msg, nil)
	return r
}
