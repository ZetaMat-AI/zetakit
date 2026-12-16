package apperr_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/ZetaMat-AI/zetakit/apperr"
)

func TestClassify(t *testing.T) {
	missing := apperr.New(apperr.NotFound, "item not found")
	cause := errors.New("private detail")
	wrapped := fmt.Errorf("lookup: %w", missing.Wrap(cause))
	if !errors.Is(wrapped, missing) || !errors.Is(wrapped, cause) {
		t.Fatal("lost application error or cause")
	}
	for _, tc := range []struct {
		name    string
		err     error
		kind    apperr.Kind
		message string
	}{
		{"success", missing.Wrap(nil), "", ""},
		{"wrapped", wrapped, apperr.NotFound, "item not found"},
		{"canceled", context.Canceled, apperr.Canceled, "request canceled"},
		{"expired", context.DeadlineExceeded, apperr.DeadlineExceeded, "request timed out"},
		{"unknown cause", cause, apperr.Internal, "internal error"},
		{"unknown category", apperr.New("other", "private"), apperr.Internal, "internal error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind, message := apperr.Classify(tc.err)
			if kind != tc.kind || message != tc.message {
				t.Fatalf("Classify = (%q, %q)", kind, message)
			}
		})
	}
}
