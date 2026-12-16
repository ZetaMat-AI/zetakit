package apperr

import (
	"context"
	"errors"
)

// Classify extracts only public fields, even through an outer fmt.Errorf.
// A nil error has no category. Unknown failures fail closed.
func Classify(err error) (Kind, string) {
	if err == nil {
		return "", ""
	}
	if app, ok := errors.AsType[*Error](err); ok && app != nil {
		switch app.kind {
		case InvalidArgument, Unauthenticated, PermissionDenied, NotFound, AlreadyExists,
			FailedPrecondition, Aborted, ResourceExhausted, Unavailable, Canceled, DeadlineExceeded:
			return app.kind, app.message
		default:
			return Internal, "internal error"
		}
	}
	switch {
	case errors.Is(err, context.Canceled):
		return Canceled, "request canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return DeadlineExceeded, "request timed out"
	default:
		return Internal, "internal error"
	}
}
