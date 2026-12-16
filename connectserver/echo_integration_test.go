//go:build integration

package connectserver_test

import (
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func TestMountEchoGRPC(t *testing.T) {
	server := httptest.NewUnstartedServer(newRouter())
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()

	client := connect.NewClient(connecthttp.NewTransport(server.Client(), server.URL, connecthttp.WithGRPC()))
	var response wrapperspb.StringValue
	if err := client.CallUnary(t.Context(), connect.Spec{Procedure: procedure}, wrapperspb.String("42"), &response); err != nil {
		t.Fatal(err)
	}
	if response.GetValue() != "found 42" {
		t.Fatalf("unexpected response: %q", response.GetValue())
	}
}
