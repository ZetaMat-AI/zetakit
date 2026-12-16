package connecterr

import (
	"regexp"
	"strings"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/protobuf/proto"

	"github.com/ZetaMat-AI/zetakit/apperr"
)

// Mapper limits ErrorInfo exchange to one trusted domain and known code/kind pairs.
// It is safe for concurrent use. Its zero value exchanges status codes only.
type Mapper struct {
	domain  string
	allowed map[string]apperr.Kind
}

// ErrorInfo.reason is an uppercase identifier of at most 63 characters.
var reasonPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,61}[A-Z0-9]$`)

// NewMapper copies a service's public business codes. An empty domain disables
// details. Invalid reasons and unsupported kinds never cross the boundary.
func NewMapper(domain string, codes map[string]apperr.Kind) Mapper {
	if domain == "" || strings.TrimSpace(domain) != domain {
		return Mapper{}
	}
	allowed := make(map[string]apperr.Kind, len(codes))
	for code, kind := range codes {
		if _, ok := codesByKind[kind]; ok && reasonPattern.MatchString(code) {
			allowed[code] = kind
		}
	}
	return Mapper{domain: domain, allowed: allowed}
}

func (m Mapper) withDetail(rpc *connect.Error, app *apperr.Error) *connect.Error {
	if m.allowed[app.Code()] != app.Kind() {
		return rpc
	}
	// Always rebuild the public detail. Never copy upstream metadata or debug JSON.
	detail, err := connectproto.NewErrorDetail(&errdetails.ErrorInfo{
		Domain: m.domain, Reason: app.Code(),
	})
	if err != nil {
		return rpc
	}
	return rpc.WithDetail(detail)
}

func (m Mapper) businessCode(rpc *connect.Error, kind apperr.Kind) string {
	if len(m.allowed) == 0 {
		return ""
	}
	var reason string
	for _, detail := range rpc.Details() {
		if detail == nil || detail.Type != "google.rpc.ErrorInfo" {
			continue
		}
		// Multiple ErrorInfo messages are ambiguous, even if one matches.
		if reason != "" {
			return ""
		}
		var info errdetails.ErrorInfo
		if err := proto.Unmarshal(detail.Value, &info); err != nil {
			return ""
		}
		if info.GetDomain() != m.domain || m.allowed[info.GetReason()] != kind {
			return ""
		}
		reason = info.GetReason()
	}
	return reason
}
