// Package set provides unordered sets with Go map key equality.
// Equal, Union, Intersection and Difference accept any combination of readers.
// Each distinct *SyncSet is snapshotted separately. Other readers must remain
// stable for the duration of the operation.
package set

import (
	"iter"
	"maps"
)

// Set holds distinct values. Its zero value is an empty set ready for use.
// Copies may share storage. Use Clone for independent changes. Concurrent
// reads are safe as long as no goroutine modifies the set.
type Set[T comparable] struct {
	items map[T]struct{}
}

// New builds a set from values without retaining the input slice.
func New[T comparable](values ...T) Set[T] {
	var s Set[T]
	s.Add(values...)
	return s
}

// Add inserts values and reports whether the set changed.
func (s *Set[T]) Add(values ...T) bool {
	if len(values) == 0 {
		return false
	}
	if s.items == nil {
		s.items = make(map[T]struct{}, len(values))
	}
	before := len(s.items)
	for _, value := range values {
		s.items[value] = struct{}{}
	}
	return len(s.items) != before
}

// Remove deletes values and reports whether the set changed.
func (s *Set[T]) Remove(values ...T) bool {
	before := len(s.items)
	for _, value := range values {
		delete(s.items, value)
	}
	return len(s.items) != before
}

// Clear removes all elements.
func (s *Set[T]) Clear() { clear(s.items) }

// Contains reports whether value belongs to the set.
func (s Set[T]) Contains(value T) bool {
	_, ok := s.items[value]
	return ok
}

// Len returns the number of distinct elements.
func (s Set[T]) Len() int { return len(s.items) }

// Empty reports whether the set has no elements.
func (s Set[T]) Empty() bool { return len(s.items) == 0 }

// All returns an iterator in unspecified order over the underlying map.
func (s Set[T]) All() iter.Seq[T] { return maps.Keys(s.items) }

// Clone makes an independent shallow copy.
func (s Set[T]) Clone() Set[T] { return Set[T]{items: maps.Clone(s.items)} }
