package connectclient

import (
	"context"
	"time"

	"connectrpc.com/connect/v2"
)

// Connect opens a stream even for unary calls. The deadline must survive
// stream creation and cover the subsequent send and receive operations.
func rpcTimeout(unary, streaming time.Duration) connect.ClientInterceptor {
	return func(next connect.ClientFunc) connect.ClientFunc {
		return func(ctx context.Context, spec connect.Spec) (connect.ClientStream, error) {
			limit := streaming
			if spec.StreamType == connect.StreamTypeUnary {
				limit = unary
			}
			if limit == 0 {
				return next(ctx, spec)
			}
			ctx, cancel := context.WithTimeout(ctx, limit)
			stream, err := next(ctx, spec)
			if err != nil {
				cancel()
				return nil, err
			}
			return &timedStream{ClientStream: stream, cancel: cancel}, nil
		}
	}
}

type timedStream struct {
	connect.ClientStream
	cancel context.CancelFunc
}

func (s *timedStream) Receive(msg any) error {
	err := s.ClientStream.Receive(msg)
	if err != nil {
		// A caller may read to EOF without explicitly closing the stream.
		s.cancel()
	}
	return err
}

func (s *timedStream) Close() error {
	defer s.cancel()
	return s.ClientStream.Close()
}
