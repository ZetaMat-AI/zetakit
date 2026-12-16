// Package httpserver manages a single net/http listener without owning the
// application's process, signal handling or dependency injection framework.
package httpserver

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"
)

// ErrAlreadyStarted is returned when a successfully started server is reused.
var ErrAlreadyStarted = errors.New("httpserver: server already started")

// Server is safe for concurrent use. Construct it with New and do not copy it.
type Server struct {
	http     *http.Server
	onError  func(error)
	mu       sync.Mutex
	started  bool
	done     chan struct{}
	serveErr error // Read only after done is closed.
}

// New prepares an HTTP/1.1 server without opening a socket. Defaults are
// 127.0.0.1:8080, 5s for headers, 15s for reads and writes and 1m idle.
func New(handler http.Handler, opts ...Option) (*Server, error) {
	if handler == nil {
		return nil, errors.New("httpserver: handler is required")
	}
	cfg := options{
		addr:   "127.0.0.1:8080",
		header: 5 * time.Second,
		read:   15 * time.Second,
		write:  15 * time.Second,
		idle:   time.Minute,
	}
	for _, apply := range opts {
		if apply == nil {
			return nil, errors.New("httpserver: nil option")
		}
		apply(&cfg)
	}
	if _, _, err := net.SplitHostPort(cfg.addr); err != nil {
		return nil, fmt.Errorf("httpserver: invalid address: %w", err)
	}
	if cfg.header < 0 || cfg.read < 0 || cfg.write < 0 || cfg.idle < 0 {
		return nil, errors.New("httpserver: timeouts must be nonnegative")
	}
	if cfg.tlsEnabled && !cfg.hasCertificate() {
		return nil, errors.New("httpserver: TLS requires a certificate or certificate provider")
	}

	var protocols http.Protocols
	protocols.SetHTTP1(true)
	protocols.SetHTTP2(cfg.http2 && cfg.tlsEnabled)
	protocols.SetUnencryptedHTTP2(cfg.http2 && !cfg.tlsEnabled)
	srv := &http.Server{
		Addr:              cfg.addr,
		Handler:           handler,
		Protocols:         &protocols,
		ReadHeaderTimeout: cfg.header,
		ReadTimeout:       cfg.read,
		WriteTimeout:      cfg.write,
		IdleTimeout:       cfg.idle,
	}
	if cfg.tlsEnabled {
		srv.TLSConfig = cfg.tls.Clone()
	}
	return &Server{http: srv, onError: cfg.onError, done: make(chan struct{})}, nil
}

// Addr reports the configured address before Start and the bound address afterwards.
func (s *Server) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.http.Addr
}

// Start binds synchronously and serves in the background. The context only
// controls startup. Call Shutdown after a successful Start, even on serve failure.
func (s *Server) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return ErrAlreadyStarted
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", s.http.Addr)
	if err != nil {
		return fmt.Errorf("httpserver: listen: %w", err)
	}
	s.http.Addr = ln.Addr().String()
	s.started = true
	go s.serve(ln)
	return nil
}

func (s *Server) serve(ln net.Listener) {
	defer close(s.done)
	var err error
	if s.http.TLSConfig != nil {
		err = s.http.ServeTLS(ln, "", "")
	} else {
		err = s.http.Serve(ln)
	}
	if errors.Is(err, http.ErrServerClosed) {
		return
	}
	// ServeTLS can fail during protocol setup before Serve takes ownership.
	if closeErr := ln.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
		err = errors.Join(err, closeErr)
	}
	if s.onError != nil {
		s.onError(err)
		return
	}
	s.serveErr = err
}

// Shutdown stops accepting requests, drains active connections and forces a
// close if draining fails. It is safe before Start and on repeated calls.
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	started := s.started
	s.mu.Unlock()
	if !started {
		return nil
	}
	err := s.http.Shutdown(ctx)
	if err != nil {
		err = errors.Join(err, s.http.Close())
	}
	select {
	case <-s.done:
		return errors.Join(err, s.serveErr)
	case <-ctx.Done():
		if err != nil {
			return err
		}
		return ctx.Err()
	}
}
