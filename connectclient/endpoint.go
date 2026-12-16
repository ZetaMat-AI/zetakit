package connectclient

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// ParseEndpoint returns a normalized origin and its effective TCP port.
// Only loopback IPs may use plaintext HTTP. Errors omit the supplied URL.
func ParseEndpoint(raw string) (*url.URL, uint16, error) {
	u, err := url.Parse(raw)
	if err != nil || !validOrigin(u) || strings.Contains(raw, "#") {
		return nil, 0, fmt.Errorf("%w: expected an origin without credentials, path, query or fragment", ErrInvalidEndpoint)
	}
	localHTTP := u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback()
	if u.Scheme != "https" && !localHTTP {
		return nil, 0, fmt.Errorf("%w: HTTPS required except for loopback IPs", ErrInvalidEndpoint)
	}
	port, err := originPort(u)
	if err != nil {
		return nil, 0, err
	}
	u.Path = ""
	return u, port, nil
}

func validOrigin(u *url.URL) bool {
	if u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return false
	}
	if u.RawQuery != "" || u.ForceQuery {
		return false
	}
	return u.Path == "" || u.EscapedPath() == "/"
}

func originPort(u *url.URL) (uint16, error) {
	if strings.HasSuffix(u.Host, ":") {
		return 0, fmt.Errorf("%w: missing port", ErrInvalidEndpoint)
	}
	if u.Port() == "" {
		if u.Scheme == "https" {
			return 443, nil
		}
		return 80, nil
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil || port == 0 {
		return 0, fmt.Errorf("%w: invalid port", ErrInvalidEndpoint)
	}
	return uint16(port), nil
}
