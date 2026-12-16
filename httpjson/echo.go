package httpjson

import "github.com/labstack/echo/v5"

type serializer struct {
	echo.DefaultJSONSerializer
	code string
	msg  string
}

// ConfigureEcho installs the success serializer and error handler together before
// echo.NewWithConfig. mapError must turn application and routing errors into safe
// responses. Explicit Failure values are already mapped. Request decoding is unchanged.
func ConfigureEcho(cfg *echo.Config, successCode, successMsg string, mapError func(*echo.Context, error) Failure) {
	cfg.JSONSerializer = serializer{code: successCode, msg: successMsg}
	write := echo.DefaultHTTPErrorHandler(false)
	cfg.HTTPErrorHandler = func(c *echo.Context, err error) {
		// An outer application error may intentionally hide its cause.
		switch err.(type) {
		case Failure, *Failure:
			write(c, err)
			return
		}
		write(c, mapError(c, err))
	}
}

func (s serializer) Serialize(c *echo.Context, value any, indent string) error {
	if _, wrapped := value.(interface{ isResult() }); !wrapped {
		value = New(s.code, s.msg, value)
	}
	return s.DefaultJSONSerializer.Serialize(c, value, indent)
}
