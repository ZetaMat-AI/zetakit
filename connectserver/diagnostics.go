package connectserver

import (
	"context"
	"log/slog"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/ZetaMat-AI/zetakit/logging"
	"github.com/ZetaMat-AI/zetakit/requestid"
)

// Diagnostics assigns a fresh request ID and logs one completion per RPC.
// Put it outside the error mapper to observe the final Connect status.
// Use logging.New or logging.Filter to include the ID in structured logs.
func Diagnostics(logger *slog.Logger) connect.ServerInterceptor {
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			start := time.Now()
			ctx = requestid.New(ctx)
			if info, ok := connect.CallInfoForServerContext(ctx); ok {
				info.ResponseHeader().Set(requestid.Header, requestid.FromContext(ctx))
			}
			err := next(ctx, spec, stream)
			level, code, outcome := requestResult(err)
			logging.LogRequest(ctx, logger, logging.Request{
				Level:      level,
				Procedure:  spec.Procedure,
				StatusCode: code,
				Outcome:    outcome,
				Duration:   time.Since(start),
			})
			return err
		}
	}
}

func requestResult(err error) (slog.Level, string, string) {
	if err == nil {
		return slog.LevelInfo, "ok", "ok"
	}
	code := connect.CodeOf(err)
	switch code {
	case connect.CodeInvalidArgument:
		return slog.LevelWarn, code.String(), "invalid"
	case connect.CodePermissionDenied, connect.CodeUnauthenticated:
		return slog.LevelWarn, code.String(), "forbidden"
	case connect.CodeCanceled:
		return slog.LevelInfo, code.String(), "canceled"
	case connect.CodeDeadlineExceeded:
		return slog.LevelWarn, code.String(), "timeout"
	case connect.CodeInternal, connect.CodeUnavailable:
		return slog.LevelError, code.String(), "error"
	default:
		return slog.LevelWarn, code.String(), "error"
	}
}
