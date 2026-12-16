//go:build integration

package connectserver_test

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/labstack/echo/v5"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/ZetaMat-AI/zetakit/connectclient"
	"github.com/ZetaMat-AI/zetakit/connectserver"
	"github.com/ZetaMat-AI/zetakit/httpserver"
)

func serveRPC(t *testing.T, limit time.Duration, method connect.Method) string {
	t.Helper()
	server := connect.NewServer()
	server.Register(method)
	router := echo.New()
	connectserver.MountEcho(router, server)
	srv, err := httpserver.New(router, httpserver.WithAddr("127.0.0.1:0"), httpserver.WithHTTP2(),
		httpserver.WithReadTimeout(limit), httpserver.WithWriteTimeout(limit))
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	return "http://" + srv.Addr()
}

func TestStreamsOutliveServerDeadlines(t *testing.T) {
	const limit = 200 * time.Millisecond
	for _, kind := range []connect.StreamType{connect.StreamTypeServer, connect.StreamTypeClient, connect.StreamTypeBidi} {
		t.Run(kind.String(), func(t *testing.T) {
			t.Parallel()
			spec := connect.Spec{Procedure: procedure, StreamType: kind}
			started := make(chan struct{})
			release := make(chan struct{})
			endpoint := serveRPC(t, limit, connect.Method{
				Spec: spec,
				Handler: func(ctx context.Context, _ connect.Spec, stream connect.ServerStream) error {
					var msg wrapperspb.StringValue
					if err := stream.Receive(&msg); err != nil {
						return err
					}
					if kind == connect.StreamTypeServer {
						if err := stream.Send(wrapperspb.String("first")); err != nil {
							return err
						}
					}
					close(started)
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-release:
					}
					if kind != connect.StreamTypeServer {
						if err := stream.Receive(&msg); err != nil {
							return err
						}
					}
					return stream.Send(&msg)
				},
			})
			client, err := connectclient.NewRemote(endpoint, connectclient.WithUnaryTimeout(limit))
			if err != nil {
				t.Fatal(err)
			}
			defer client.CloseIdleConnections()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var stream connect.ClientStream
			if kind == connect.StreamTypeServer {
				stream, err = client.Connect.CallServerStream(ctx, spec, wrapperspb.String("last"))
			} else {
				stream, err = client.Connect.CallClientStream(ctx, spec)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Close()
			if kind == connect.StreamTypeServer {
				var first wrapperspb.StringValue
				if err := stream.Receive(&first); err != nil || first.Value != "first" {
					t.Fatalf("first = %q, err = %v", first.Value, err)
				}
			} else {
				if err := stream.Send(wrapperspb.String("first")); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			// Cross both absolute HTTP deadlines before the last request and response.
			<-time.After(2 * limit)
			close(release)
			if kind != connect.StreamTypeServer {
				if err := stream.Send(wrapperspb.String("last")); err != nil {
					t.Fatal(err)
				}
				if err := stream.CloseSend(); err != nil {
					t.Fatal(err)
				}
			}
			var response wrapperspb.StringValue
			if err := stream.Receive(&response); err != nil || response.Value != "last" {
				t.Fatalf("response = %q, err = %v", response.Value, err)
			}
			if err := stream.Receive(&response); !errors.Is(err, io.EOF) {
				t.Fatalf("expected EOF, got %v", err)
			}
		})
	}
}

func TestRemoteTimeouts(t *testing.T) {
	const limit = 200 * time.Millisecond
	for _, tc := range []struct {
		name   string
		kind   connect.StreamType
		option connectclient.Option
		cancel bool
	}{
		{"unary", connect.StreamTypeUnary, connectclient.WithUnaryTimeout(limit), false},
		{"stream", connect.StreamTypeServer, connectclient.WithStreamTimeout(limit), false},
		{"caller cancels", connect.StreamTypeServer, connectclient.WithStreamTimeout(0), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			spec := connect.Spec{Procedure: procedure, StreamType: tc.kind}
			stopped := make(chan struct{})
			endpoint := serveRPC(t, 0, connect.Method{
				Spec: spec,
				Handler: func(ctx context.Context, _ connect.Spec, s connect.ServerStream) error {
					defer close(stopped)
					var msg wrapperspb.StringValue
					if err := s.Receive(&msg); err != nil {
						return err
					}
					if tc.kind == connect.StreamTypeServer {
						if err := s.Send(&msg); err != nil {
							return err
						}
					}
					<-ctx.Done()
					return ctx.Err()
				},
			})
			client, err := connectclient.NewRemote(endpoint, tc.option)
			if err != nil {
				t.Fatal(err)
			}
			defer client.CloseIdleConnections()
			parent, stop := context.WithTimeout(t.Context(), 5*time.Second)
			defer stop()
			ctx, cancel := context.WithCancel(parent)
			defer cancel()
			msg := wrapperspb.String("hello")
			var res wrapperspb.StringValue
			want := connect.CodeDeadlineExceeded
			if tc.kind == connect.StreamTypeUnary {
				err = client.Connect.CallUnary(ctx, spec, msg, &res)
			} else {
				stream, openErr := client.Connect.CallServerStream(ctx, spec, msg)
				if openErr != nil {
					t.Fatal(openErr)
				}
				defer stream.Close()
				if err := stream.Receive(&res); err != nil {
					t.Fatal(err)
				}
				if tc.cancel {
					want = connect.CodeCanceled
					cancel()
				}
				err = stream.Receive(&res)
			}
			if connect.CodeOf(err) != want || parent.Err() != nil {
				t.Fatalf("got %v, parent %v, want %v", err, parent.Err(), want)
			}
			select {
			case <-stopped:
			case <-parent.Done():
				t.Fatal("handler did not observe cancellation")
			}
		})
	}
}
