// Package connectserver provides Connect server diagnostics and HTTP routing.
package connectserver

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/labstack/echo/v5"
)

// MountEcho registers the server's procedures and service fallbacks on Echo v5.
// Call it once after registering all services and before serving requests.
// Streaming routes remove the fixed HTTP write deadline and, for streaming
// uploads, the read deadline. Request context deadlines still apply.
func MountEcho(router *echo.Echo, server *connect.Server, opts ...connecthttp.Option) {
	streams := make(map[string]connect.StreamType)
	for spec := range server.Specs() {
		if spec.StreamType != connect.StreamTypeUnary {
			streams[spec.Procedure] = spec.StreamType
		}
	}
	connecthttp.Mount(echoMux{router: router, streams: streams}, server, opts...)
}

type echoMux struct {
	router  *echo.Echo
	streams map[string]connect.StreamType
}

var _ connecthttp.ServeMux = echoMux{}

func (m echoMux) Handle(pattern string, handler http.Handler) {
	if kind, ok := m.streams[pattern]; ok {
		handler = streamingHandler(handler, kind)
	}
	// Convert only service subtrees ("/pkg.Service/") to Echo wildcards.
	if strings.HasSuffix(pattern, "/") {
		pattern += "*"
	}
	m.router.Any(pattern, echo.WrapHandler(handler))
}

func streamingHandler(next http.Handler, kind connect.StreamType) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		controller := http.NewResponseController(w)
		// A server stream still has just one request message. Keep the read
		// deadline for that message, but allow a long-lived response.
		if kind&connect.StreamTypeClient != 0 {
			if err := controller.SetReadDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
				http.Error(w, "cannot set stream deadline", http.StatusInternalServerError)
				return
			}
		}
		if err := controller.SetWriteDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
			http.Error(w, "cannot set stream deadline", http.StatusInternalServerError)
			return
		}
		next.ServeHTTP(w, r)
	})
}
