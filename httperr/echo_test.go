package httperr_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"

	"github.com/ZetaMat-AI/zetakit/apperr"
	"github.com/ZetaMat-AI/zetakit/httperr"
)

func TestEchoHandler(t *testing.T) {
	private := errors.New("private storage failure")
	missing := apperr.New(apperr.NotFound, "user not found", apperr.WithCode("USER_NOT_FOUND"))
	for _, tc := range []struct {
		name          string
		err           error
		status        int
		code, message string
	}{
		{"wrapped", fmt.Errorf("lookup: %w", missing.Wrap(private)), 404, "USER_NOT_FOUND", "user not found"},
		{"invalid", apperr.New(apperr.InvalidArgument, "bad input"), 400, "invalid_argument", "bad input"},
		{"precondition", apperr.New(apperr.FailedPrecondition, "locked"), 400, "failed_precondition", "locked"},
		{"auth", apperr.New(apperr.Unauthenticated, "sign in"), 401, "unauthenticated", "sign in"},
		{"denied", apperr.New(apperr.PermissionDenied, "denied"), 403, "permission_denied", "denied"},
		{"exists", apperr.New(apperr.AlreadyExists, "duplicate"), 409, "already_exists", "duplicate"},
		{"aborted", apperr.New(apperr.Aborted, "conflict"), 409, "aborted", "conflict"},
		{"quota", apperr.New(apperr.ResourceExhausted, "limited"), 429, "resource_exhausted", "limited"},
		{"unavailable", apperr.New(apperr.Unavailable, "offline"), 503, "unavailable", "offline"},
		{"timeout", context.DeadlineExceeded, 504, "deadline_exceeded", "request timed out"},
		{"canceled", context.Canceled, 499, "canceled", "request canceled"},
		{"unknown", private, 500, "internal", "internal error"},
		{"internal", apperr.New(apperr.Internal, "private", apperr.WithCode("PRIVATE")), 500, "internal", "internal error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := echo.NewWithConfig(echo.Config{HTTPErrorHandler: httperr.EchoHandler()})
			e.GET("/", func(*echo.Context) error { return tc.err })
			w := httptest.NewRecorder()
			e.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
			var body map[string]string
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if w.Code != tc.status || len(body) != 2 || body["code"] != tc.code || body["message"] != tc.message {
				t.Fatalf("unexpected response: %d %s", w.Code, w.Body)
			}
			if !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") || w.Header().Get("WWW-Authenticate") != "" {
				t.Fatalf("unexpected headers: %v", w.Header())
			}
		})
	}
}

func TestEchoResponseHandling(t *testing.T) {
	e := echo.NewWithConfig(echo.Config{
		HTTPErrorHandler: httperr.EchoHandler(httperr.WithChallenge("Basic"), httperr.WithChallenge("Bearer")),
	})
	e.HEAD("/auth", func(*echo.Context) error { return apperr.New(apperr.Unauthenticated, "sign in") })
	e.GET("/done", func(c *echo.Context) error {
		if err := c.String(http.StatusOK, "done"); err != nil {
			return err
		}
		return errors.New("late failure")
	})
	for _, tc := range []struct {
		method, path    string
		status          int
		body, challenge string
	}{
		{http.MethodHead, "/auth", 401, "", "Bearer"},
		{http.MethodGet, "/done", 200, "done", ""},
		{http.MethodGet, "/missing", 404, `{"message":"Not Found"}`, ""},
		{http.MethodPost, "/done", 405, `{"message":"Method Not Allowed"}`, ""},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			e.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
			if w.Code != tc.status || strings.TrimSpace(w.Body.String()) != tc.body || w.Header().Get("WWW-Authenticate") != tc.challenge {
				t.Fatalf("unexpected response: %d %s %v", w.Code, w.Body, w.Header())
			}
		})
	}
}
