package requestid_test

import (
	"context"
	"testing"

	"github.com/ZetaMat-AI/zetakit/requestid"
)

func TestNew(t *testing.T) {
	parent, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx := requestid.New(parent)
	id := requestid.FromContext(ctx)
	nested := requestid.New(ctx)
	if requestid.FromContext(parent) != "" || id == "" || requestid.FromContext(nested) == id || requestid.FromContext(ctx) != id {
		t.Fatal("request IDs were not isolated")
	}
	cancel()
	if nested.Err() != context.Canceled {
		t.Fatal("lost cancellation")
	}
}
