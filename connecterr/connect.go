// Package connecterr translates between application errors and Connect or gRPC status codes.
package connecterr

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"

	"github.com/ZetaMat-AI/zetakit/apperr"
)

type mapping struct {
	kind     apperr.Kind
	fallback string
}

// Only codes in this map may cross a service boundary.
var mappingsByCode = map[connect.Code]mapping{
	connect.CodeInvalidArgument:    {kind: apperr.InvalidArgument, fallback: "invalid argument"},
	connect.CodeUnauthenticated:    {kind: apperr.Unauthenticated, fallback: "authentication required"},
	connect.CodePermissionDenied:   {kind: apperr.PermissionDenied, fallback: "permission denied"},
	connect.CodeNotFound:           {kind: apperr.NotFound, fallback: "not found"},
	connect.CodeAlreadyExists:      {kind: apperr.AlreadyExists, fallback: "already exists"},
	connect.CodeFailedPrecondition: {kind: apperr.FailedPrecondition, fallback: "failed precondition"},
	connect.CodeAborted:            {kind: apperr.Aborted, fallback: "operation aborted"},
	connect.CodeResourceExhausted:  {kind: apperr.ResourceExhausted, fallback: "resource exhausted"},
	connect.CodeUnavailable:        {kind: apperr.Unavailable, fallback: "service unavailable"},
	connect.CodeCanceled:           {kind: apperr.Canceled, fallback: "request canceled"},
	connect.CodeDeadlineExceeded:   {kind: apperr.DeadlineExceeded, fallback: "request timed out"},
}

var codesByKind = func() map[apperr.Kind]connect.Code {
	codes := make(map[apperr.Kind]connect.Code, len(mappingsByCode))
	for code, m := range mappingsByCode {
		if _, exists := codes[m.kind]; exists {
			panic("connecterr: duplicate status mapping for " + string(m.kind))
		}
		codes[m.kind] = code
	}
	return codes
}()

// ToConnect returns a wire-safe error. Local codec failures retain their status,
// never their message or details. Unclassified upstream errors remain private.
func ToConnect(err error) error {
	return Mapper{}.ToConnect(err)
}

// ToConnect translates a server error, adding only a registered business code.
func (m Mapper) ToConnect(err error) error {
	if err == nil {
		return nil
	}
	kind, message := apperr.Classify(err)
	if code, ok := codesByKind[kind]; ok {
		rpc := connect.NewError(code, message).WithCause(err)
		if app, ok := errors.AsType[*apperr.Error](err); ok && app != nil {
			return m.withDetail(rpc, app)
		}
		return rpc
	}
	if connectErr, ok := errors.AsType[*connect.Error](err); ok && connectErr != nil && !connectErr.IsRemote() {
		if m, allowed := mappingsByCode[connectErr.Code()]; allowed {
			return connect.NewError(connectErr.Code(), m.fallback).WithCause(err)
		}
	}
	return connect.NewError(connect.CodeInternal, "internal error").WithCause(err)
}

// FromConnect converts a downstream failure without exposing its message.
// Callers can still inspect the original error using errors.Is/As.
func FromConnect(err error) error {
	return Mapper{}.FromConnect(err)
}

// FromConnect accepts only matching ErrorInfo details. It always uses the
// local fallback message and preserves the original error as a cause.
func (mapper Mapper) FromConnect(err error) error {
	if err == nil {
		return nil
	}
	connectErr, ok := errors.AsType[*connect.Error](err)
	if !ok || connectErr == nil {
		return err
	}
	m, allowed := mappingsByCode[connectErr.Code()]
	if !allowed {
		return apperr.New(apperr.Internal, "internal error").Wrap(err)
	}
	switch m.kind {
	case apperr.Canceled:
		err = errors.Join(context.Canceled, err)
	case apperr.DeadlineExceeded:
		err = errors.Join(context.DeadlineExceeded, err)
	}
	code := mapper.businessCode(connectErr, m.kind)
	return apperr.New(m.kind, m.fallback, apperr.WithCode(code)).Wrap(err)
}
