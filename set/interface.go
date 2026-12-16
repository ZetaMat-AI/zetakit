package set

import "iter"

// Reader provides read-only access to a set. All yields each element once
// in unspecified order. Concurrency guarantees depend on the implementation.
type Reader[T comparable] interface {
	Contains(T) bool
	Len() int
	Empty() bool
	All() iter.Seq[T]
}

// Mutable adds batch updates to Reader. Add and Remove report whether the
// membership changed.
type Mutable[T comparable] interface {
	Reader[T]
	Add(...T) bool
	Remove(...T) bool
	Clear()
}

var (
	_ Reader[int]  = Set[int]{}
	_ Mutable[int] = (*Set[int])(nil)
	_ Mutable[int] = (*SyncSet[int])(nil)
)
