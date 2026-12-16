// Package logging provides request-correlated JSON loggers without changing slog.Default.
package logging

import (
	"context"
	"io"
	"log/slog"

	"github.com/ZetaMat-AI/zetakit/requestid"
)

// New writes filtered JSON at Info level by default. The caller owns out.
// Use a fixed event name and a non-nil writer. Nil options are ignored.
func New(out io.Writer, opts ...Option) *slog.Logger {
	cfg := configure(opts)
	var h slog.Handler = slog.NewJSONHandler(out, &slog.HandlerOptions{Level: cfg.level})
	if cfg.service != "" {
		h = h.WithAttrs([]slog.Attr{slog.String("service", cfg.service)})
	}
	return slog.New(handler{next: h, cfg: cfg})
}

// Filter applies the same request ID and field policy to any destination.
// WithLevel and WithServiceName only apply to New. The destination owns those settings here.
func Filter(next slog.Handler, opts ...Option) slog.Handler {
	return handler{next: next, cfg: configure(opts)}
}

// Filter before JSON encoding so discarded groups leave no empty objects.
func (h handler) allowed(attr slog.Attr) bool {
	switch attr.Key {
	case "component", ProcedureKey, "protocol", StatusCodeKey, OutcomeKey, "address":
		return attr.Value.Kind() == slog.KindString
	case DurationMSKey:
		kind := attr.Value.Kind()
		return kind == slog.KindInt64 || kind == slog.KindUint64 || kind == slog.KindFloat64
	case "request_id", "trace_id", "span_id", "service", slog.TimeKey, slog.LevelKey, slog.MessageKey, slog.SourceKey:
		return false
	}
	kind, ok := h.cfg.fields[attr.Key]
	return ok && attr.Value.Kind() == kind
}

type handler struct {
	next slog.Handler
	cfg  options
}

var _ slog.Handler = handler{}

func (h handler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	filtered := make([]slog.Attr, 0, len(attrs))
	for _, attr := range attrs {
		if h.allowed(attr) {
			filtered = append(filtered, attr)
		}
	}
	h.next = h.next.WithAttrs(filtered)
	return h
}

func (h handler) WithGroup(name string) slog.Handler {
	h.next = h.next.WithGroup(name)
	return h
}

func (h handler) Handle(ctx context.Context, r slog.Record) error {
	safe := slog.NewRecord(r.Time, r.Level, r.Message, r.PC)
	if id := requestid.FromContext(ctx); id != "" {
		safe.AddAttrs(slog.String("request_id", id))
	}
	if h.cfg.traceIDs != nil {
		traceID, spanID := h.cfg.traceIDs(ctx)
		if traceID != "" && spanID != "" {
			safe.AddAttrs(slog.String("trace_id", traceID), slog.String("span_id", spanID))
		}
	}
	r.Attrs(func(a slog.Attr) bool {
		if h.allowed(a) {
			safe.AddAttrs(a)
		}
		return true
	})
	return h.next.Handle(ctx, safe)
}
