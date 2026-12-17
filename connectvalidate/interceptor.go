// Package connectvalidate validates Protobuf requests at the Connect boundary.
package connectvalidate

import (
	"context"
	"errors"
	"strconv"
	"strings"

	rules "buf.build/gen/go/bufbuild/protovalidate/protocolbuffers/go/buf/validate"
	"buf.build/go/protovalidate"
	"connectrpc.com/connect/v2"
	"connectrpc.com/validate"

	"github.com/ZetaMat-AI/zetakit/connecterr"
	"github.com/ZetaMat-AI/zetakit/i18n"
)

// MessageFunc returns public text for a rule, or "" to use the default.
// It must be safe for concurrent requests. Never include request values.
type MessageFunc func(ctx context.Context, procedure, field, reason string) string

type options struct {
	message    MessageFunc
	translator i18n.Translator
}

// Option configures request validation at server construction.
type Option func(*options)

// WithTranslator resolves field messages after any explicit MessageFunc.
// Install connecterr.WithTranslator on the outer interceptor to negotiate locale.
func WithTranslator(t i18n.Translator) Option {
	return func(o *options) { o.translator = t }
}

// WithMessage sets an optional message catalog lookup. A nil lookup restores defaults.
func WithMessage(fn MessageFunc) Option {
	return func(o *options) { o.message = fn }
}

// Interceptor validates each received message. Install inside connecterr.Interceptor
// and after authentication. The validator's raw messages may include request data.
func Interceptor(opts ...Option) connect.ServerInterceptor {
	var cfg options
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	check := validate.NewServerInterceptor(validate.WithoutErrorDetails())
	return func(next connect.ServerFunc) connect.ServerFunc {
		checked := check(next)
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			err := checked(ctx, spec, stream)
			return cfg.translate(ctx, spec.Procedure, err)
		}
	}
}

func (o options) translate(ctx context.Context, procedure string, err error) error {
	rpc, ok := errors.AsType[*connect.Error](err)
	if !ok || rpc == nil || rpc.IsRemote() || rpc.Code() != connect.CodeInvalidArgument {
		return err
	}
	switch cause := rpc.Unwrap().(type) {
	case *protovalidate.ValidationError:
		return connecterr.InvalidRequest(err, o.violations(ctx, procedure, cause)...)
	case *protovalidate.CompilationError, *protovalidate.RuntimeError:
		return connect.NewError(connect.CodeInternal, "internal error").WithCause(err)
	default:
		return err
	}
}

// Limit the number of gRPC status details even for large repeated requests.
const maxViolations = 16

var ruleSeparator = strings.NewReplacer(".", "_", "-", "_")

func (o options) violations(ctx context.Context, procedure string, failure *protovalidate.ValidationError) []connecterr.FieldViolation {
	n := min(len(failure.Violations), maxViolations)
	fields := make([]connecterr.FieldViolation, 0, n)
	for _, violation := range failure.Violations[:n] {
		v := violation.Proto
		field := fieldPath(v.GetField())
		reason := strings.ToUpper(ruleSeparator.Replace(v.GetRuleId()))
		fields = append(fields, connecterr.FieldViolation{
			Field: field, Reason: reason, Description: o.description(ctx, procedure, field, reason, violation),
		})
	}
	return fields
}

func fieldPath(path *rules.FieldPath) string {
	var b strings.Builder
	for i, part := range path.GetElements() {
		if i > 0 {
			b.WriteByte('.')
		}
		b.WriteString(part.GetFieldName())
		// Only repeated indices are public. Map keys can be user data.
		if part.HasIndex() {
			b.WriteByte('[')
			b.WriteString(strconv.FormatUint(part.GetIndex(), 10))
			b.WriteByte(']')
		}
	}
	return b.String()
}

func (o options) description(ctx context.Context, procedure, field, reason string, violation *protovalidate.Violation) string {
	if o.message != nil {
		if text := o.message(ctx, procedure, field, reason); text != "" {
			return text
		}
	}
	if o.translator != nil {
		service, method, _ := strings.Cut(strings.TrimPrefix(procedure, "/"), "/")
		suffix := reason
		if field != "" {
			suffix = field + "." + reason
		}
		params := ruleParams(reason, violation)
		for _, key := range []string{service + "." + method + "." + suffix, service + "." + suffix, "validation." + reason} {
			if text := o.translator.Translate(ctx, key, params); text != "" {
				return text
			}
		}
	}
	switch reason {
	case "REQUIRED", "STRING_NOT_BLANK":
		return "must not be blank"
	case "STRING_MAX_LEN":
		return "too long"
	case "STRING_MIN_LEN":
		return "too short"
	default:
		return "invalid value"
	}
}

// Only numeric schema limits may be interpolated. Never use FieldValue or
// the raw violation text, which can contain user input.
func ruleParams(reason string, v *protovalidate.Violation) map[string]any {
	if !v.RuleValue.IsValid() {
		return nil
	}
	limit, ok := v.RuleValue.Interface().(uint64)
	if !ok {
		return nil
	}
	switch reason {
	case "STRING_MAX_LEN":
		return map[string]any{"max": limit}
	case "STRING_MIN_LEN":
		return map[string]any{"min": limit}
	}
	return nil
}
