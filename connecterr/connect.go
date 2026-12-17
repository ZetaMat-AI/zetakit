// Package connecterr translates between application errors and Connect or gRPC status codes.
package connecterr

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"

	"github.com/ZetaMat-AI/zetakit/apperr"
	"github.com/ZetaMat-AI/zetakit/i18n"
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

// ToConnect translates a server error, publishing only local validation fields or a registered business code.
func (m Mapper) ToConnect(err error) error {
	return m.toConnect(context.Background(), err, nil)
}

func (m Mapper) toConnect(ctx context.Context, err error, t i18n.Translator) error {
	if err == nil {
		return nil
	}
	kind, message := apperr.Classify(err)
	if code, ok := codesByKind[kind]; ok {
		app, _ := errors.AsType[*apperr.Error](err)
		if t != nil {
			message = localize(ctx, t, kind, app, message)
		}
		rpc := connect.NewError(code, message).WithCause(err)
		if app != nil {
			if rejected, ok := errors.AsType[*invalidRequest](err); ok && kind == apperr.InvalidArgument {
				return rejected.withFields(rpc)
			}
			return m.withDetail(rpc, app)
		}
		return rpc
	}
	if connectErr, ok := errors.AsType[*connect.Error](err); ok && connectErr != nil && !connectErr.IsRemote() {
		if m, allowed := mappingsByCode[connectErr.Code()]; allowed {
			return connect.NewError(connectErr.Code(), i18n.Message(ctx, t, string(m.kind), m.fallback, nil)).WithCause(err)
		}
	}
	return connect.NewError(connect.CodeInternal, i18n.Message(ctx, t, string(apperr.Internal), "internal error", nil)).WithCause(err)
}

func localize(ctx context.Context, t i18n.Translator, kind apperr.Kind, app *apperr.Error, fallback string) string {
	key := string(kind)
	if app == nil {
		return i18n.Message(ctx, t, key, fallback, nil)
	}
	if app.Code() != "" {
		key = app.Code()
	}
	return i18n.Message(ctx, t, key, fallback, app.Params())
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
