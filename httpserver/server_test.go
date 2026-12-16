package httpserver

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestNew(t *testing.T) {
	h := http.NotFoundHandler()
	if _, err := New(nil); err == nil {
		t.Fatal("nil handler accepted")
	}
	for name, opt := range map[string]Option{
		"nil":            nil,
		"addr":           WithAddr(""),
		"read":           WithReadTimeout(-1),
		"header":         WithReadHeaderTimeout(-1),
		"write":          WithWriteTimeout(-1),
		"idle":           WithIdleTimeout(-1),
		"nil tls":        WithTLSConfig(nil),
		"no certificate": WithTLSConfig(&tls.Config{}),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := New(h, opt); err == nil {
				t.Fatal("invalid option accepted")
			}
		})
	}
	s, err := New(h, WithReadTimeout(-1), WithReadTimeout(time.Second), WithHTTP2())
	if err != nil {
		t.Fatal(err)
	}
	if s.http.ReadTimeout != time.Second || !s.http.Protocols.UnencryptedHTTP2() {
		t.Fatal("later options must override earlier settings")
	}
	if s.http.ReadHeaderTimeout != 5*time.Second || s.http.WriteTimeout != 15*time.Second || s.http.IdleTimeout != time.Minute {
		t.Fatal("unexpected defaults or option handling")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.Start(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("start: %v", err)
	}
	if err := s.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
}

type failingListener struct{}

var errAccept = errors.New("accept failed")

func (failingListener) Accept() (net.Conn, error) { return nil, errAccept }
func (failingListener) Close() error              { return nil }
func (failingListener) Addr() net.Addr            { return &net.TCPAddr{} }

func TestServeFailure(t *testing.T) {
	var failure error
	s, err := New(http.NotFoundHandler(), WithErrorHandler(func(err error) { failure = err }))
	if err != nil {
		t.Fatal(err)
	}
	s.serve(failingListener{})
	if !errors.Is(failure, errAccept) {
		t.Fatalf("missing accept error: %v", failure)
	}
	withoutCallback, err := New(http.NotFoundHandler())
	if err != nil {
		t.Fatal(err)
	}
	withoutCallback.started = true
	withoutCallback.serve(failingListener{})
	if err := withoutCallback.Shutdown(t.Context()); !errors.Is(err, errAccept) {
		t.Fatalf("shutdown lost serving error: %v", err)
	}
}
