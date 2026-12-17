package auth

import (
	"context"
	"maps"

	"connectrpc.com/connect/v2"
)

// Interceptor takes a snapshot of rules and authorizes each procedure before
// dispatch. When enabled, missing policies deny access. A principal already
// bound to the context must come from a trusted in-process caller.
func (g *Guard) Interceptor(rules Rules) connect.ServerInterceptor {
	rules = maps.Clone(rules)
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			info, ok := connect.CallInfoForServerContext(ctx)
			var headers requestHeaders
			if ok {
				headers = info.RequestHeader()
			}
			ctx, err := g.authorize(ctx, headers, rules[spec.Procedure])
			if err != nil {
				return err
			}
			return next(ctx, spec, stream)
		}
	}
}
