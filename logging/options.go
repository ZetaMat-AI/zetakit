package logging

import (
	"context"
	"log/slog"
)

// Option configures one logger. Later options override earlier ones.
type Option func(*options)

type options struct {
	service  string
	level    slog.Leveler
	fields   map[string]slog.Kind
	traceIDs func(context.Context) (string, string)
}

// WithServiceName adds a constant service field. An empty name omits the field.
func WithServiceName(name string) Option {
	return func(o *options) { o.service = name }
}

// WithLevel sets the minimum level. A *slog.LevelVar can change it at runtime.
func WithLevel(level slog.Leveler) Option {
	return func(o *options) { o.level = level }
}

// WithTraceIDs supplies trusted trace and span IDs. The callback must be safe
// for concurrent use. Returning an empty ID omits both fields.
func WithTraceIDs(fn func(context.Context) (traceID, spanID string)) Option {
	return func(o *options) { o.traceIDs = fn }
}

// WithField allows a custom scalar field. Built-in fields keep their original
// rules. Groups, LogValuer and Any values are never accepted.
func WithField(key string, kind slog.Kind) Option {
	return func(o *options) {
		if key == "" {
			return
		}
		switch kind {
		case slog.KindString, slog.KindBool, slog.KindInt64, slog.KindUint64, slog.KindFloat64, slog.KindDuration, slog.KindTime:
			if o.fields == nil {
				o.fields = make(map[string]slog.Kind)
			}
			o.fields[key] = kind
		}
	}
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
