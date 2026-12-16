package connecterr

import (
	"context"

	"connectrpc.com/connect/v2"
)

// Interceptor maps server failures to safe protocol statuses without business codes.
func Interceptor() connect.ServerInterceptor {
	return Mapper{}.Interceptor()
}

// Interceptor translates each returned error once, including registered business
// codes. Place it inside diagnostics and outside authorization and application code.
func (m Mapper) Interceptor() connect.ServerInterceptor {
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			return m.ToConnect(next(ctx, spec, stream))
		}
	}
}
