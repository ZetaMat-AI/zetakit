package connecterr

import (
	"context"
	"strings"

	"connectrpc.com/connect/v2"

	"github.com/ZetaMat-AI/zetakit/i18n"
)

type options struct{ translator i18n.Translator }

// Option configures the server error interceptor.
type Option func(*options)

// WithTranslator localizes public messages while retaining native status details.
func WithTranslator(t i18n.Translator) Option {
	return func(o *options) { o.translator = t }
}

// Interceptor maps server failures to safe protocol statuses without business codes.
func Interceptor(opts ...Option) connect.ServerInterceptor {
	return Mapper{}.Interceptor(opts...)
}

// Interceptor translates each returned error once, including registered business
// codes. Place it inside diagnostics and outside authorization and application code.
func (m Mapper) Interceptor(opts ...Option) connect.ServerInterceptor {
	var cfg options
	for _, apply := range opts {
		if apply != nil {
			apply(&cfg)
		}
	}
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			if cfg.translator != nil {
				if info, ok := connect.CallInfoForServerContext(ctx); ok {
					ctx = i18n.WithAcceptLanguage(ctx, strings.Join(info.RequestHeader().Values("Accept-Language"), ","))
				}
			}
			err := next(ctx, spec, stream)
			return m.toConnect(ctx, err, cfg.translator)
		}
	}
}
