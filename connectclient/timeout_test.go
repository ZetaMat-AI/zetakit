package connectclient

import (
	"context"
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect/v2"
)

func TestRemoteDeadlines(t *testing.T) {
	for _, tc := range []struct {
		name          string
		opts          []Option
		unary, stream time.Duration
	}{
		{"defaults", nil, 3 * time.Second, 0},
		{"unary only", []Option{WithUnaryTimeout(time.Second)}, time.Second, 0},
		{"separate", []Option{WithUnaryTimeout(time.Second), WithStreamTimeout(time.Minute)}, time.Second, time.Minute},
		{"legacy", []Option{WithTimeout(time.Second)}, time.Second, time.Second},
		{"reset stream", []Option{WithTimeout(time.Second), WithStreamTimeout(0)}, time.Second, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				stop := errors.New("stop before network")
				var opened context.Context
				inspect := func(_ connect.ClientFunc) connect.ClientFunc {
					return func(ctx context.Context, spec connect.Spec) (connect.ClientStream, error) {
						opened = ctx
						want := tc.stream
						if spec.StreamType == connect.StreamTypeUnary {
							want = tc.unary
						}
						end, ok := ctx.Deadline()
						if ok != (want > 0) || ok && time.Until(end) != want {
							t.Fatalf("%v deadline = %v, want duration %v", spec.StreamType, end, want)
						}
						return nil, stop
					}
				}
				client, err := NewRemote("https://example.org", append(tc.opts, WithInterceptors(inspect))...)
				if err != nil {
					t.Fatal(err)
				}
				defer client.CloseIdleConnections()
				for _, kind := range []connect.StreamType{connect.StreamTypeUnary, connect.StreamTypeServer, connect.StreamTypeClient, connect.StreamTypeBidi} {
					_, err := client.Connect.CallClientStream(t.Context(), connect.Spec{StreamType: kind})
					if !errors.Is(err, stop) {
						t.Fatal(err)
					}
					if _, ok := opened.Deadline(); ok && opened.Err() != context.Canceled {
						t.Fatal("failed open did not release deadline")
					}
				}
			})
		})
	}
}

type testStream struct{ connect.ClientStream }

func (testStream) Receive(any) error { return io.EOF }
func (testStream) Close() error      { return nil }

func TestDeadlineLifetime(t *testing.T) {
	parent, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	var child context.Context
	open := rpcTimeout(time.Hour, time.Hour)(func(ctx context.Context, _ connect.Spec) (connect.ClientStream, error) {
		child = ctx
		return testStream{}, nil
	})
	for _, closeEarly := range []bool{false, true} {
		stream, err := open(parent, connect.Spec{StreamType: connect.StreamTypeBidi})
		if err != nil {
			t.Fatal(err)
		}
		want, _ := parent.Deadline()
		if end, ok := child.Deadline(); !ok || !end.Equal(want) || child.Err() != nil {
			t.Fatal("lost the caller's earlier deadline or canceled at open")
		}
		if closeEarly {
			if err := stream.Close(); err != nil {
				t.Fatal(err)
			}
		} else if err := stream.Receive(nil); !errors.Is(err, io.EOF) {
			t.Fatalf("expected EOF, got %v", err)
		}
		if child.Err() != context.Canceled || parent.Err() != nil {
			t.Fatal("only the derived context should be canceled")
		}
	}
}
