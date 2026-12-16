// Package configcenter loads validated configuration snapshots from a single source.
package configcenter

import (
	"context"
	"io"
	"os"
)

// Source represents one configuration document. Close releases any listener.
type Source interface {
	Load(context.Context) ([]byte, error)
	io.Closer
}

// Notifier signals that the document may have changed. Callbacks can be
// concurrent or out of order. The binding always re-reads the latest document.
type Notifier interface {
	Watch(notify func()) error
}

// File loads a local document. Use WithPollInterval to watch atomic replacements.
type File string

var _ Source = File("")

// Load reads the file afresh, including after an atomic rename.
func (f File) Load(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return os.ReadFile(string(f))
}

// Close is a no-op because Load never holds a file open between reads.
func (File) Close() error { return nil }
