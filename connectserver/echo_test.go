package connectserver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/labstack/echo/v5"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/ZetaMat-AI/zetakit/connectserver"
)

const procedure = "/example.v1.Directory/Lookup"

func newRouter(opts ...connecthttp.Option) *echo.Echo {
	server := connect.NewServer()
	server.Register(connect.Method{
		Spec: connect.Spec{Procedure: procedure},
		Handler: func(_ context.Context, _ connect.Spec, stream connect.ServerStream) error {
			var request wrapperspb.StringValue
			if err := stream.Receive(&request); err != nil {
				return err
			}
			return stream.Send(wrapperspb.String("found " + request.GetValue()))
		},
	})
	router := echo.New()
	connectserver.MountEcho(router, server, opts...)
	router.GET("/healthz", func(c *echo.Context) error {
		return c.NoContent(http.StatusNoContent)
	})
	return router
}

func TestMountEcho(t *testing.T) {
	router := newRouter(connecthttp.WithReadMaxBytes(4))
	for _, tc := range []struct {
		name, path, body string
		status           int
		code             string
	}{
		{"exact method", procedure, `"42"`, http.StatusOK, ""},
		{"read limit", procedure, `"123"`, http.StatusTooManyRequests, "resource_exhausted"},
		{"unknown method", "/example.v1.Directory/Other", `""`, http.StatusNotImplemented, "unimplemented"},
		{"unknown service", "/example.v1.Other/Lookup", `""`, http.StatusNotFound, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Connect-Protocol-Version", "1")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", w.Code, tc.status, w.Body)
			}
			if tc.status == http.StatusOK && strings.TrimSpace(w.Body.String()) != `"found 42"` {
				t.Fatalf("unexpected result: %s", w.Body)
			}
			if tc.code == "" {
				return
			}
			var result struct{ Code string }
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Code != tc.code {
				t.Fatalf("code = %q, want %q", result.Code, tc.code)
			}
		})
	}
}

func TestMountEchoPreservesHTTPRoutes(t *testing.T) {
	w := httptest.NewRecorder()
	newRouter().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if w.Code != http.StatusNoContent {
		t.Fatalf("health status = %d", w.Code)
	}
}

type deadlineRecorder struct {
	*httptest.ResponseRecorder
	read, write bool
}

func (w *deadlineRecorder) SetReadDeadline(d time.Time) error {
	w.read = d.IsZero()
	return nil
}

func (w *deadlineRecorder) SetWriteDeadline(d time.Time) error {
	w.write = d.IsZero()
	return nil
}

func TestDeadlinesOnlyClearedForStreamingRoutes(t *testing.T) {
	server := connect.NewServer()
	for name, kind := range map[string]connect.StreamType{
		"Unary": connect.StreamTypeUnary, "Upload": connect.StreamTypeClient,
		"Watch": connect.StreamTypeServer, "Chat": connect.StreamTypeBidi,
	} {
		server.Register(connect.Method{
			Spec:    connect.Spec{Procedure: "/test.Service/" + name, StreamType: kind},
			Handler: func(context.Context, connect.Spec, connect.ServerStream) error { return nil },
		})
	}
	router := echo.New()
	connectserver.MountEcho(router, server)
	router.POST("/http", func(c *echo.Context) error { return c.NoContent(http.StatusNoContent) })
	for _, tc := range []struct {
		path        string
		read, write bool
	}{
		{"/http", false, false},
		{"/test.Service/Unknown", false, false},
		{"/test.Service/Unary", false, false},
		{"/test.Service/Watch", false, true},
		{"/test.Service/Upload", true, true},
		{"/test.Service/Chat", true, true},
	} {
		t.Run(tc.path, func(t *testing.T) {
			w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
			router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, tc.path, nil))
			if w.read != tc.read || w.write != tc.write {
				t.Fatalf("cleared read=%v write=%v, want %v %v", w.read, w.write, tc.read, tc.write)
			}
		})
	}
}
