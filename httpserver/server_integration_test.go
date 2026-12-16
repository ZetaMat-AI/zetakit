//go:build integration

package httpserver

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestProtocols(t *testing.T) {
	fixture := httptest.NewTLSServer(http.NotFoundHandler())
	defer fixture.Close()
	for _, tc := range []struct {
		name  string
		tls   bool
		major int
	}{
		{"http1", false, 1}, {"h2c", false, 2}, {"tls h2", true, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := []Option{WithAddr("127.0.0.1:0"), WithHTTP2()}
			var proto http.Protocols
			proto.SetHTTP1(tc.major == 1)
			proto.SetHTTP2(tc.tls)
			proto.SetUnencryptedHTTP2(tc.major == 2 && !tc.tls)
			tr := &http.Transport{Protocols: &proto}
			defer tr.CloseIdleConnections()
			scheme := "http"
			if tc.tls {
				scheme = "https"
				opts = append(opts, WithTLSConfig(&tls.Config{Certificates: fixture.TLS.Certificates}))
				tr.TLSClientConfig = fixture.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
			}
			s, err := New(http.NotFoundHandler(), opts...)
			if err != nil {
				t.Fatal(err)
			}
			startup, cancel := context.WithCancel(t.Context())
			defer cancel()
			if err := s.Start(startup); err != nil {
				t.Fatal(err)
			}
			cancel()
			ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
			defer stop()
			defer func() {
				if err := s.Shutdown(ctx); err != nil {
					t.Error(err)
				}
			}()
			if err := s.Start(ctx); !errors.Is(err, ErrAlreadyStarted) {
				t.Fatalf("second start: %v", err)
			}
			other, err := New(http.NotFoundHandler(), WithAddr(s.Addr()))
			if err != nil {
				t.Fatal(err)
			}
			if err := other.Start(ctx); err == nil {
				t.Fatal("occupied port accepted")
			}
			client := http.Client{Transport: tr, Timeout: 3 * time.Second}
			res, err := client.Get(scheme + "://" + s.Addr())
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != 404 || res.ProtoMajor != tc.major {
				t.Fatalf("got %s %s", res.Proto, res.Status)
			}
			if err := s.Shutdown(ctx); err != nil {
				t.Fatal(err)
			}
			listener, err := net.Listen("tcp", s.Addr())
			if err != nil {
				t.Fatal(err)
			}
			listener.Close()
		})
	}
}

func TestShutdownInflight(t *testing.T) {
	for _, tc := range []struct {
		name  string
		force bool
	}{{"graceful", false}, {"force close", true}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			entered := make(chan struct{})
			release := make(chan struct{})
			finished := make(chan struct{})
			s, err := New(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(finished)
				close(entered)
				select {
				case <-r.Context().Done():
				case <-release:
					w.WriteHeader(http.StatusNoContent)
				case <-ctx.Done():
				}
			}), WithAddr("127.0.0.1:0"))
			if err != nil {
				t.Fatal(err)
			}
			if !tc.force {
				// Let the handler complete only after the listener stops accepting requests.
				s.http.RegisterOnShutdown(sync.OnceFunc(func() { close(release) }))
			}
			if err := s.Start(ctx); err != nil {
				t.Fatal(err)
			}
			defer s.Shutdown(ctx)
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+s.Addr(), nil)
			if err != nil {
				t.Fatal(err)
			}
			result := make(chan error, 1)
			go func() {
				res, err := http.DefaultClient.Do(req)
				if err == nil {
					res.Body.Close()
					if res.StatusCode != 204 {
						err = errors.New(res.Status)
					}
				}
				result <- err
			}()
			select {
			case <-entered:
			case err := <-result:
				t.Fatalf("request failed: %v", err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			shutdown, stop := context.WithCancel(ctx)
			defer stop()
			if tc.force {
				stop()
			}
			err = s.Shutdown(shutdown)
			if tc.force && !errors.Is(err, context.Canceled) || !tc.force && err != nil {
				t.Fatalf("shutdown: %v", err)
			}
			select {
			case <-finished:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if err := <-result; (err != nil) != tc.force {
				t.Fatalf("request: %v", err)
			}
		})
	}
}
