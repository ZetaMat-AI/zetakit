// Package connectserver mounts Connect services on HTTP routers.
package connectserver

import (
	"net/http"
	"strings"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/labstack/echo/v5"
)

// MountEcho registers the server's procedures and service fallbacks on Echo v5.
// Call it once after registering all services and before serving requests.
// Options are forwarded to connecthttp.Mount without changing its defaults.
func MountEcho(router *echo.Echo, server *connect.Server, opts ...connecthttp.Option) {
	connecthttp.Mount(echoMux{router: router}, server, opts...)
}

type echoMux struct {
	router *echo.Echo
}

var _ connecthttp.ServeMux = echoMux{}

func (m echoMux) Handle(pattern string, handler http.Handler) {
	// Convert only service subtrees ("/pkg.Service/") to Echo wildcards.
	if strings.HasSuffix(pattern, "/") {
		pattern += "*"
	}
	m.router.Any(pattern, echo.WrapHandler(handler))
}
