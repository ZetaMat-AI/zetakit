package connecterr_test

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect/v2"
	"github.com/ZetaMat-AI/zetakit/apperr"
	"github.com/ZetaMat-AI/zetakit/connecterr"
)

func TestInterceptor(t *testing.T) {
	mapper := connecterr.NewMapper(testDomain, map[string]apperr.Kind{testCode: apperr.NotFound})
	missing := apperr.New(apperr.NotFound, "user not found", apperr.WithCode(testCode))
	for _, tc := range []struct {
		name        string
		interceptor connect.ServerInterceptor
		failure     error
		code        connect.Code
		details     int
	}{
		{"success", connecterr.Interceptor(), nil, 0, 0},
		{"status only", connecterr.Interceptor(), missing, connect.CodeNotFound, 0},
		{"registered", mapper.Interceptor(), missing, connect.CodeNotFound, 1},
		{"unknown", mapper.Interceptor(), errors.New("private"), connect.CodeInternal, 0},
		{"canceled", mapper.Interceptor(), context.Canceled, connect.CodeCanceled, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			next := tc.interceptor(func(context.Context, connect.Spec, connect.ServerStream) error {
				calls++
				return tc.failure
			})
			err := next(t.Context(), connect.Spec{}, nil)
			if calls != 1 || !errors.Is(err, tc.failure) {
				t.Fatalf("calls=%d error=%v", calls, err)
			}
			if tc.failure == nil {
				return
			}
			rpc, ok := errors.AsType[*connect.Error](err)
			if !ok || rpc.Code() != tc.code || len(rpc.Details()) != tc.details || rpc.Message() == "private" {
				t.Fatalf("unexpected error %v", err)
			}
		})
	}
}
