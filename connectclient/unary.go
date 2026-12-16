package connectclient

import (
	"context"

	"connectrpc.com/connect/v2"
)

// UnaryFunc matches a generated unary service method.
type UnaryFunc[Req, Res any] func(context.Context, *Req) (*Res, error)

// Unary calls fn once with fresh client metadata and returns its result unchanged.
// For explicit request headers or response metadata, call the generated method directly.
func Unary[Req, Res any](ctx context.Context, fn UnaryFunc[Req, Res], req *Req) (*Res, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if fn == nil {
		return nil, ErrNilMethod
	}
	ctx, _ = connect.NewClientContext(ctx)
	return fn(ctx, req)
}
