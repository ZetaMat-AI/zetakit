package apperr

// Kind is a stable error category. An unrecognized kind is treated as Internal.
type Kind string

const (
	InvalidArgument    Kind = "invalid_argument"
	Unauthenticated    Kind = "unauthenticated"
	PermissionDenied   Kind = "permission_denied"
	NotFound           Kind = "not_found"
	AlreadyExists      Kind = "already_exists"
	FailedPrecondition Kind = "failed_precondition"
	Aborted            Kind = "aborted"
	ResourceExhausted  Kind = "resource_exhausted"
	Unavailable        Kind = "unavailable"
	Canceled           Kind = "canceled"
	DeadlineExceeded   Kind = "deadline_exceeded"
	Internal           Kind = "internal"
)
