package apperr

// FieldViolation is a reviewed field error. Key and Params are only used for
// translation. The wire format always keeps the stable field and reason.
type FieldViolation struct {
	Field  string         `json:"field"`
	Reason string         `json:"reason"`
	Msg    string         `json:"msg"`
	Key    string         `json:"-"`
	Params map[string]any `json:"-"`
}
