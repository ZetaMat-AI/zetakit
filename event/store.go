package event

import (
	"context"
	"errors"
	"time"
)

var (
	// ErrConflict means the stream has moved since the caller loaded it.
	ErrConflict = errors.New("event: unexpected stream sequence")
	// ErrIncomplete means a history cannot be safely replayed.
	ErrIncomplete = errors.New("event: incomplete or invalid stream")
)

// Stream identifies one aggregate independently of storage and serialization.
type Stream struct {
	AggregateType string
	AggregateID   string
}

// Entry is an immutable, encoded fact. Preserve its ID across retries.
type Entry struct {
	ID         string
	Type       string
	OccurredAt time.Time
	Payload    []byte
}

// Record adds the position and storage timestamp assigned on append.
type Record struct {
	Entry
	Sequence   int64
	RecordedAt time.Time
}

// Until selects an inclusive prefix by sequence or recording time.
// Its zero value requests the whole stream.
type Until struct {
	Sequence   int64
	RecordedAt time.Time
}

// Validate rejects ambiguous and negative positions.
func (u Until) Validate() error {
	if u.Sequence < 0 || (u.Sequence != 0 && !u.RecordedAt.IsZero()) {
		return errors.New("event: invalid stream position")
	}
	return nil
}

// Appender appends at expected+1, or returns ErrConflict. An empty stream
// starts at zero. The caller owns the transaction and must roll back on error.
type Appender interface {
	Append(ctx context.Context, stream Stream, expected int64, entry Entry) error
}

// Reader loads records from sequence one in ascending order. Missing streams
// and times before the first record return an empty slice.
type Reader interface {
	Load(ctx context.Context, stream Stream, until Until) ([]Record, error)
}

// Store combines the transaction-bound append and history read capabilities.
type Store interface {
	Appender
	Reader
}

// Replay folds a complete prefix into a zero-value state. apply must be pure:
// it must not persist, dispatch or raise events. Errors discard partial state.
func Replay[S any](ctx context.Context, records []Record, apply func(S, Record) (S, error)) (S, error) {
	var zero, state S
	if apply == nil {
		return zero, errors.New("event: missing reducer")
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	for i, r := range records {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		if r.Sequence != int64(i+1) || r.RecordedAt.IsZero() || (i > 0 && r.RecordedAt.Before(records[i-1].RecordedAt)) {
			return zero, ErrIncomplete
		}
		next, err := apply(state, r)
		if err != nil {
			return zero, err
		}
		state = next
	}
	return state, nil
}
