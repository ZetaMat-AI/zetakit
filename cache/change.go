package cache

// Change carries a complete projection for additions and modifications.
// Deletions carry only ID and Kind. Object is then the zero value.
type Change[K comparable, T any] struct {
	Kind   ChangeKind
	ID     K
	Object T
}

// ChangeKind classifies a resource relative to the preceding snapshot.
type ChangeKind uint8

// The zero value is unspecified.
const (
	Added ChangeKind = iota + 1
	Modified
	Deleted
)
