package connectclient

import (
	"context"
	"crypto/tls"
	"errors"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
)

func TestParseEndpoint(t *testing.T) {
	for _, tc := range []struct {
		endpoint string
		origin   string
		port     uint16
	}{
		{"https://catalog.example/", "https://catalog.example", 443},
		{"http://127.0.0.1", "http://127.0.0.1", 80},
		{"http://[::1]:9000", "http://[::1]:9000", 9000},
	} {
		t.Run(tc.endpoint, func(t *testing.T) {
			u, port, err := ParseEndpoint(tc.endpoint)
			if err != nil || u.String() != tc.origin || port != tc.port {
				t.Fatalf("ParseEndpoint = %v, %d, %v", u, port, err)
			}
		})
	}
	for _, endpoint := range []string{
		"", "http://example.org", "https://svc:0", "https://svc:65536", "https://svc/path",
		"https://svc?", "https://svc#fragment", "https://user@svc",
	} {
		if _, err := NewRemote(endpoint); !errors.Is(err, ErrInvalidEndpoint) {
			t.Errorf("NewRemote(%q) error = %v", endpoint, err)
		}
	}
}

func TestTransportOptions(t *testing.T) {
	if _, err := NewInProcess(nil); !errors.Is(err, ErrNilServer) {
		t.Fatalf("nil server error = %v", err)
	}
	s := connect.NewServer()
	for name, opt := range map[string]Option{
		"request timeout":   WithTimeout(time.Second),
		"unary timeout":     WithUnaryTimeout(time.Second),
		"stream timeout":    WithStreamTimeout(time.Minute),
		"handshake timeout": WithTLSHandshakeTimeout(time.Second),
		"dial timeout":      WithDialTimeout(time.Second),
		"idle timeout":      WithIdleConnTimeout(time.Minute),
		"pool":              WithMaxIdleConns(4),
		"TLS":               WithTLSConfig(&tls.Config{}),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := NewInProcess(s, opt); !errors.Is(err, ErrInvalidOption) {
				t.Fatalf("in-process option error = %v", err)
			}
			client, err := NewRemote("https://example.org", opt)
			if err != nil {
				t.Fatal(err)
			}
			client.CloseIdleConnections()
		})
	}
	for _, opt := range []Option{nil, WithTimeout(0), WithUnaryTimeout(0), WithStreamTimeout(-1),
		WithDialTimeout(-1), WithTLSHandshakeTimeout(0), WithIdleConnTimeout(0),
		WithMaxIdleConns(0), WithTLSConfig(nil), WithTLSConfig(&tls.Config{}), WithInterceptors(nil)} {
		if _, err := NewRemote("http://127.0.0.1", opt); !errors.Is(err, ErrInvalidOption) {
			t.Errorf("invalid remote option error = %v", err)
		}
	}
}

func TestUnaryIsolation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	ctx, parent := connect.NewClientContext(ctx)
	parent.RequestHeader().Set("X-Parent", "one")
	deadline, _ := ctx.Deadline()
	var seen sync.Map
	request := new(int)
	failure := errors.New("downstream failure")
	call := func(child context.Context, req *int) (*int, error) {
		info, ok := connect.CallInfoForClientContext(child)
		if !ok || info == parent || info.RequestHeader().Has("X-Parent") {
			t.Error("client metadata leaked across calls")
			return nil, failure
		}
		if _, exists := seen.LoadOrStore(info, true); exists {
			t.Error("client metadata reused")
		}
		if end, ok := child.Deadline(); !ok || !end.Equal(deadline) || req != request {
			t.Error("lost request or deadline")
		}
		return nil, failure
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			if _, err := Unary(ctx, call, request); err != failure {
				t.Errorf("downstream error = %v", err)
			}
		})
	}
	wg.Wait()
	if _, err := Unary[int, int](ctx, nil, request); !errors.Is(err, ErrNilMethod) {
		t.Errorf("nil method error = %v", err)
	}
	cancel()
	if _, err := Unary(ctx, call, request); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled call error = %v", err)
	}
}
