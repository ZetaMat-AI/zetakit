package logging_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/ZetaMat-AI/zetakit/logging"
	"github.com/ZetaMat-AI/zetakit/requestid"
)

func TestLogRequest(t *testing.T) {
	var out bytes.Buffer
	ctx := requestid.New(t.Context())
	logger := logging.New(&out,
		logging.WithServiceName("catalog"),
		logging.WithTraceIDs(func(context.Context) (string, string) { return "trace", "span" }),
	)
	logger.DebugContext(ctx, "filtered")
	logging.LogRequest(ctx, logger, logging.Request{
		Level:      slog.LevelWarn,
		Procedure:  "/example/Get",
		StatusCode: "not_found",
		Outcome:    "error",
		Duration:   250 * time.Microsecond,
	})
	var row map[string]any
	if err := json.Unmarshal(out.Bytes(), &row); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]any{
		"request_id": requestid.FromContext(ctx),
		"trace_id":   "trace", "span_id": "span",
		"level": "WARN", "msg": "request.completed", "service": "catalog",
		"procedure": "/example/Get", "status_code": "not_found",
		"outcome": "error", "duration_ms": 0.25,
	} {
		if row[key] != want {
			t.Errorf("%s=%v, want %v", key, row[key], want)
		}
	}
}

func TestFilter(t *testing.T) {
	var out bytes.Buffer
	h := logging.Filter(slog.NewJSONHandler(&out, nil),
		logging.WithField("region", slog.KindString),
		logging.WithField("trace_id", slog.KindString),
		logging.WithField("request_id", slog.KindString),
	)
	logger := slog.New(h).With("region", "east", "secret", "private", "trace_id", "spoofed")
	logger.WithGroup("discarded").Info("event",
		"token", "private", "duration_ms", "private", "address", 123,
		"region", true, "request_id", "spoofed",
	)
	for _, key := range []string{"private", "spoofed", "discarded"} {
		if strings.Contains(out.String(), key) {
			t.Fatalf("unexpected field %q in %s", key, out.String())
		}
	}
	if !strings.Contains(out.String(), `"region":"east"`) {
		t.Fatal(out.String())
	}
}
