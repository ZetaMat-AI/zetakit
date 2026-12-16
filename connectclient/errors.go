package connectclient

import "errors"

var (
	// ErrInvalidEndpoint identifies an unsupported or malformed gRPC origin.
	ErrInvalidEndpoint = errors.New("connectclient: invalid endpoint")
	// ErrInvalidOption identifies invalid values or options for the wrong transport.
	ErrInvalidOption = errors.New("connectclient: invalid option")
	// ErrNilServer indicates that NewInProcess received no server.
	ErrNilServer = errors.New("connectclient: nil server")
	// ErrNilMethod indicates that Unary received no method.
	ErrNilMethod = errors.New("connectclient: nil unary method")
)
