package connecterr

import (
	"errors"
	"slices"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/protobuf/proto"

	"github.com/ZetaMat-AI/zetakit/apperr"
)

// FieldViolation identifies a rejected request field. An empty Field denotes a
// message-level rule. Use Reason for translation and Description as a fallback.
type FieldViolation struct {
	Field, Reason, Description string
}

type invalidRequest struct {
	cause  error
	fields []FieldViolation
}

func (e *invalidRequest) Error() string { return "request validation failed" }
func (e *invalidRequest) Unwrap() error { return e.cause }

// InvalidRequest marks locally checked fields for publication by the error
// interceptor. Pass only schema paths, stable reasons and reviewed public text.
func InvalidRequest(cause error, fields ...FieldViolation) error {
	rejected := &invalidRequest{cause: cause, fields: slices.Clone(fields)}
	return apperr.New(apperr.InvalidArgument, rejected.Error()).Wrap(rejected)
}

func (e *invalidRequest) withFields(rpc *connect.Error) *connect.Error {
	bad := &errdetails.BadRequest{}
	for _, field := range e.fields {
		if !reasonPattern.MatchString(field.Reason) {
			field.Reason = "INVALID_VALUE"
		}
		bad.FieldViolations = append(bad.FieldViolations, &errdetails.BadRequest_FieldViolation{
			Field: field.Field, Reason: field.Reason, Description: field.Description,
		})
	}
	if len(bad.FieldViolations) == 0 {
		return rpc
	}
	detail, err := connectproto.NewErrorDetail(bad)
	if err != nil {
		return rpc
	}
	return rpc.WithDetail(detail)
}

// FieldViolations decodes google.rpc.BadRequest for client display only.
// FromConnect never republishes details received from another service.
func FieldViolations(err error) []FieldViolation {
	rpc, ok := errors.AsType[*connect.Error](err)
	if !ok || rpc == nil || rpc.Code() != connect.CodeInvalidArgument {
		return nil
	}
	for _, d := range rpc.Details() {
		if d == nil || d.Type != "google.rpc.BadRequest" {
			continue
		}
		var bad errdetails.BadRequest
		if proto.Unmarshal(d.Value, &bad) != nil {
			return nil
		}
		fields := make([]FieldViolation, 0, len(bad.FieldViolations))
		for _, v := range bad.FieldViolations {
			fields = append(fields, FieldViolation{Field: v.GetField(), Reason: v.GetReason(), Description: v.GetDescription()})
		}
		return fields
	}
	return nil
}
