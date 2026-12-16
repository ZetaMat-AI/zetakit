package httpjson_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"

	"github.com/ZetaMat-AI/zetakit/httpjson"
)

func TestResult(t *testing.T) {
	type user struct {
		ID int `json:"id"`
	}
	body, err := json.Marshal(httpjson.New("OK", "done", user{ID: 7}))
	if err != nil {
		t.Fatal(err)
	}
	var got httpjson.Result[user]
	if err := json.Unmarshal(body, &got); err != nil || got.Data.ID != 7 || got.Code != "OK" || got.Msg != "done" {
		t.Fatalf("round trip: %+v, %v", got, err)
	}
}

func TestEcho(t *testing.T) {
	var cfg echo.Config
	httpjson.ConfigureEcho(&cfg, "OK", "done", func(_ *echo.Context, err error) httpjson.Failure {
		return httpjson.NewFailure(echo.StatusCode(err), "FAILED", "failed")
	})
	e := echo.NewWithConfig(cfg)
	ready := httpjson.New("READY", "ready", false)
	e.GET("/nil", func(c *echo.Context) error { return c.JSON(http.StatusOK, nil) })
	e.GET("/wrapped", func(c *echo.Context) error { return c.JSON(http.StatusOK, ready) })
	e.GET("/ptr", func(c *echo.Context) error { return c.JSON(http.StatusOK, &ready) })
	e.POST("/data", func(c *echo.Context) error {
		var data []int
		if err := c.Bind(&data); err != nil {
			return err
		}
		return c.JSON(http.StatusCreated, data)
	})
	e.Any("/error", func(*echo.Context) error { return httpjson.NewFailure(http.StatusForbidden, "DENIED", "denied") })
	e.GET("/business", func(*echo.Context) error { return httpjson.NewFailure(http.StatusOK, "MISSING", "missing") })
	for _, tc := range []struct {
		method, path string
		status       int
		body         string
	}{
		{"GET", "/nil", 200, `{"code":"OK","msg":"done","data":null}`},
		{"GET", "/wrapped", 200, `{"code":"READY","msg":"ready","data":false}`},
		{"GET", "/ptr", 200, `{"code":"READY","msg":"ready","data":false}`},
		{"POST", "/data", 201, `{"code":"OK","msg":"done","data":[1,2]}`},
		{"GET", "/error", 403, `{"code":"DENIED","msg":"denied","data":null}`},
		{"GET", "/missing", 404, `{"code":"FAILED","msg":"failed","data":null}`},
		{"HEAD", "/error", 403, ""},
		{"GET", "/business", 200, `{"code":"MISSING","msg":"missing","data":null}`},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader("[1,2]"))
			req.Header.Set("Content-Type", echo.MIMEApplicationJSON)
			w := httptest.NewRecorder()
			e.ServeHTTP(w, req)
			if w.Code != tc.status || strings.TrimSpace(w.Body.String()) != tc.body {
				t.Fatalf("got %d %s", w.Code, w.Body)
			}
		})
	}
}
