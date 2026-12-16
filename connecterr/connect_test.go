package connecterr_test

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect/v2"

	"github.com/ZetaMat-AI/zetakit/apperr"
	"github.com/ZetaMat-AI/zetakit/connecterr"
)

func TestDownstreamError(t *testing.T) {
	for _, tc := range []struct {
		code    connect.Code
		kind    apperr.Kind
		message string
		cause   error
	}{
		{connect.CodePermissionDenied, apperr.PermissionDenied, "permission denied", nil},
		{connect.CodeCanceled, apperr.Canceled, "request canceled", context.Canceled},
		{connect.CodeDeadlineExceeded, apperr.DeadlineExceeded, "request timed out", context.DeadlineExceeded},
		{connect.CodeUnknown, apperr.Internal, "internal error", nil},
	} {
		t.Run(tc.code.String(), func(t *testing.T) {
			remote := connect.NewError(tc.code, "private detail").WithRemote()
			err := connecterr.FromConnect(remote)
			kind, message := apperr.Classify(err)
			if kind != tc.kind || message != tc.message || !errors.Is(err, remote) {
				t.Fatalf("downstream error = (%q, %q), %v", kind, message, err)
			}
			if tc.cause != nil && !errors.Is(err, tc.cause) {
				t.Fatalf("lost %v", tc.cause)
			}
		})
	}
}

func TestServerError(t *testing.T) {
	if connecterr.ToConnect(nil) != nil || connecterr.FromConnect(nil) != nil {
		t.Fatal("unexpected error on success")
	}
	cause := errors.New("private detail")
	if connecterr.FromConnect(cause) != cause {
		t.Fatal("non-Connect error was changed")
	}
	for _, tc := range []struct {
		name    string
		err     error
		code    connect.Code
		message string
	}{
		{"reviewed", apperr.New(apperr.NotFound, "item not found").Wrap(cause), connect.CodeNotFound, "item not found"},
		{"unclassified", cause, connect.CodeInternal, "internal error"},
		{"local codec", connect.NewError(connect.CodeInvalidArgument, "private detail"), connect.CodeInvalidArgument, "invalid argument"},
		{"unmapped remote", connect.NewError(connect.CodeNotFound, "private detail").WithRemote(), connect.CodeInternal, "internal error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := connecterr.ToConnect(tc.err)
			wire, ok := errors.AsType[*connect.Error](err)
			if !ok || wire.Code() != tc.code || wire.Message() != tc.message || !errors.Is(err, tc.err) {
				t.Fatalf("server error = %v", err)
			}
		})
	}
}
