package set

import (
	"iter"
	"sync"
)

// SyncSet is an unordered set safe for concurrent use. Its zero value is
// ready for use. Do not copy a SyncSet after first use. Pass a pointer or
// call Clone for an independent set.
//
// Operations on two distinct sets take separate snapshots. They do not
// guarantee a single point-in-time view of both sets.
type SyncSet[T comparable] struct {
	mu     sync.RWMutex
	values Set[T]
}

// NewSync builds a concurrent set from the supplied values.
func NewSync[T comparable](values ...T) *SyncSet[T] {
	return &SyncSet[T]{values: New(values...)}
}

// Add inserts the entire batch atomically and reports whether the set changed.
func (s *SyncSet[T]) Add(values ...T) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.values.Add(values...)
}

// Remove deletes the entire batch atomically and reports whether the set changed.
func (s *SyncSet[T]) Remove(values ...T) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.values.Remove(values...)
}

// Clear removes all elements.
func (s *SyncSet[T]) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values.Clear()
}

// Contains reports whether value belongs to the set.
func (s *SyncSet[T]) Contains(value T) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.values.Contains(value)
}

// Len returns the current number of distinct elements.
func (s *SyncSet[T]) Len() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.values.Len()
}

// Empty reports whether the set has no elements.
func (s *SyncSet[T]) Empty() bool { return s.Len() == 0 }

// Snapshot returns an independent, shallow copy as an ordinary Set.
func (s *SyncSet[T]) Snapshot() Set[T] {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.values.Clone()
}

// All captures a snapshot now. Iteration holds no locks and may modify s.
func (s *SyncSet[T]) All() iter.Seq[T] { return s.Snapshot().All() }

// Clone returns an independent concurrent set with the same elements.
func (s *SyncSet[T]) Clone() *SyncSet[T] {
	return &SyncSet[T]{values: s.Snapshot()}
}
