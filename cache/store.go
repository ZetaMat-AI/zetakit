package cache

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
)

// KeyFunc returns the same stable resource ID as Change.ID. It must be pure.
// Keys must be valid Go map keys with stable, reflexive equality.
type KeyFunc[K comparable, T any] func(T) K

// StoreReader is a live, concurrency-safe view. Each call observes a single
// committed batch. Values and their nested data must be treated as immutable.
type StoreReader[K comparable, T any] interface {
	Get(obj T) (T, bool)
	GetByKey(id K) (T, bool)
	List() []T
	ListKeys() []K
}

// Store keeps one object per ID. Add and Update are upserts. Deleting a
// missing key succeeds. Replace and Apply reject invalid input atomically.
type Store[K comparable, T any] interface {
	StoreReader[K, T]
	Add(obj T) error
	Update(obj T) error
	Delete(obj T) error
	DeleteByKey(id K) error
	Replace(objects []T) error
	Apply(batch []Change[K, T]) error
}

// NewStore creates a concurrency-safe store. Do not mutate stored objects.
func NewStore[K comparable, T any](key KeyFunc[K, T]) (Store[K, T], error) {
	s, err := newStore(key, nil)
	if err != nil {
		return nil, err
	}
	return s, nil
}

type store[K comparable, T any] struct {
	mu      sync.RWMutex
	key     KeyFunc[K, T]
	items   map[K]T
	indices map[string]*index[K, T]
}

func newStore[K comparable, T any](key KeyFunc[K, T], indexers Indexers[T]) (*store[K, T], error) {
	if key == nil {
		return nil, errors.New("cache: missing key function")
	}
	s := &store[K, T]{key: key, items: make(map[K]T), indices: make(map[string]*index[K, T])}
	if err := s.AddIndexers(indexers); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *store[K, T]) Get(obj T) (T, bool) { return s.GetByKey(s.key(obj)) }

func (s *store[K, T]) GetByKey(id K) (T, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.items[id]
	return item, ok
}

func (s *store[K, T]) List() []T {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Collect(maps.Values(s.items))
}

func (s *store[K, T]) ListKeys() []K {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Collect(maps.Keys(s.items))
}

func (s *store[K, T]) Add(obj T) error {
	return s.Apply([]Change[K, T]{{Kind: Added, ID: s.key(obj), Object: obj}})
}

func (s *store[K, T]) Update(obj T) error {
	return s.Apply([]Change[K, T]{{Kind: Modified, ID: s.key(obj), Object: obj}})
}

func (s *store[K, T]) Delete(obj T) error { return s.DeleteByKey(s.key(obj)) }

func (s *store[K, T]) DeleteByKey(id K) error {
	return s.Apply([]Change[K, T]{{Kind: Deleted, ID: id}})
}

func (s *store[K, T]) Replace(objects []T) error {
	return s.commit(&objects, nil, nil)
}

func (s *store[K, T]) Apply(batch []Change[K, T]) error {
	return s.commit(nil, batch, nil)
}

// notification captures the state before and after a committed change.
type notification[T any] struct {
	kind         ChangeKind
	old, current T
}

// collect folds a list and its catch-up changes into a single target per ID.
// Preserve first occurrence order so a batch has deterministic delivery.
func (s *store[K, T]) collect(initial *[]T, batch []Change[K, T]) ([]K, map[K]Change[K, T], error) {
	size := len(batch)
	if initial != nil {
		size += len(*initial)
	}
	pending := make(map[K]Change[K, T], size)
	keys := make([]K, 0, size)
	if initial != nil {
		for _, obj := range *initial {
			id := s.key(obj)
			if _, dup := pending[id]; dup {
				return nil, nil, fmt.Errorf("cache: duplicate key %v", id)
			}
			keys = append(keys, id)
			pending[id] = Change[K, T]{Kind: Added, ID: id, Object: obj}
		}
	}
	for _, change := range batch {
		switch change.Kind {
		case Added, Modified:
			if s.key(change.Object) != change.ID {
				return nil, nil, fmt.Errorf("cache: inconsistent key %v", change.ID)
			}
		case Deleted:
		default:
			return nil, nil, fmt.Errorf("cache: unknown change kind %d", change.Kind)
		}
		if _, seen := pending[change.ID]; !seen {
			keys = append(keys, change.ID)
		}
		pending[change.ID] = change
	}

	return keys, pending, nil
}

// commit publishes the entire batch under one lock. Standalone writes pass
// nil for events to avoid retaining another copy of every old and new object.
func (s *store[K, T]) commit(initial *[]T, batch []Change[K, T], events *[]notification[T]) error {
	if initial == nil && len(batch) == 0 {
		return nil
	}
	keys, pending, err := s.collect(initial, batch)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if initial != nil {
		for id := range s.items {
			if _, keep := pending[id]; !keep {
				keys = append(keys, id)
				pending[id] = Change[K, T]{Kind: Deleted, ID: id}
			}
		}
	}
	staged, err := s.stageIndexes(pending)
	if err != nil {
		return err
	}
	if events != nil {
		*events = make([]notification[T], 0, len(keys))
	}
	for _, id := range keys {
		change := pending[id]
		old, exists := s.items[id]
		if change.Kind == Deleted && !exists {
			continue
		}
		for name, idx := range s.indices {
			idx.replace(id, staged[name][id])
		}
		kind := Added
		if change.Kind == Deleted {
			delete(s.items, id)
			kind = Deleted
		} else {
			s.items[id] = change.Object
			if exists {
				kind = Modified
			}
		}
		if events != nil {
			*events = append(*events, notification[T]{kind: kind, old: old, current: change.Object})
		}
	}
	return nil
}

// stageIndexes computes all fallible index keys before mutating published state.
func (s *store[K, T]) stageIndexes(pending map[K]Change[K, T]) (map[string]map[K][]string, error) {
	staged := make(map[string]map[K][]string, len(s.indices))
	for name, idx := range s.indices {
		values := make(map[K][]string, len(pending))
		for id, change := range pending {
			if change.Kind == Deleted {
				continue
			}
			terms, err := idx.fn(change.Object)
			if err != nil {
				return nil, fmt.Errorf("cache: index %q key %v: %w", name, id, err)
			}
			values[id] = slices.Clone(terms)
		}
		staged[name] = values
	}
	return staged, nil
}
