package apperr_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/ZetaMat-AI/zetakit/apperr"
)

func TestBusinessCode(t *testing.T) {
	const code = "ITEM_NOT_FOUND"
	missing := apperr.New(apperr.NotFound, "item not found", apperr.WithCode(code))
	cause := errors.New("private detail")
	err := fmt.Errorf("lookup: %w", missing.Wrap(cause))
	app, ok := errors.AsType[*apperr.Error](err)
	if !ok || app.Kind() != apperr.NotFound || app.Code() != code || app.Message() != "item not found" {
		t.Fatal("lost typed error fields")
	}
	if !errors.Is(err, missing) || !errors.Is(err, cause) || !apperr.IsCode(err, code) || missing.Unwrap() != nil {
		t.Fatal("lost cause, sentinel or code")
	}
	outer := apperr.New(apperr.InvalidArgument, "invalid", apperr.WithCode("FIRST"), apperr.WithCode("LAST")).Wrap(err)
	if apperr.IsCode(outer, code) || !apperr.IsCode(outer, "LAST") {
		t.Error("outer error must take precedence")
	}
	if apperr.IsCode(nil, code) || apperr.IsCode(err, "") || apperr.IsCode(cause, code) || apperr.IsCode(err, "item_not_found") {
		t.Error("unexpected code match")
	}
	if apperr.New(apperr.NotFound, "missing").Code() != "" {
		t.Error("unexpected default code")
	}
}
