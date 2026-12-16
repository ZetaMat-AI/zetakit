package logging

import (
	"context"
	"log/slog"
	"time"
)

const (
	RequestCompleted = "request.completed"
	ProcedureKey     = "procedure"
	StatusCodeKey    = "status_code"
	OutcomeKey       = "outcome"
	DurationMSKey    = "duration_ms"
)

// DurationMS preserves fractional milliseconds for sub-millisecond requests.
func DurationMS(elapsed time.Duration) slog.Attr {
	return slog.Float64(DurationMSKey, float64(elapsed)/float64(time.Millisecond))
}

// Request describes a completed operation. Use a registered procedure name
// and bounded status and outcome values, never raw request data.
type Request struct {
	Level      slog.Level
	Procedure  string
	StatusCode string
	Outcome    string
	Duration   time.Duration
}

// LogRequest uses the configured handler and preserves request and trace IDs.
func LogRequest(ctx context.Context, logger *slog.Logger, req Request) {
	logger.LogAttrs(ctx, req.Level, RequestCompleted,
		slog.String(ProcedureKey, req.Procedure),
		slog.String(StatusCodeKey, req.StatusCode),
		slog.String(OutcomeKey, req.Outcome),
		DurationMS(req.Duration),
	)
}
