package cache

import (
	"errors"
	"fmt"
	"maps"
	"slices"
)

// IndexFunc returns zero or more terms for one object. It runs under the
// store lock and must not call the store or perform blocking work.
type IndexFunc[T any] func(T) ([]string, error)

// Indexers associates unique, nonempty names with secondary index functions.
type Indexers[T any] map[string]IndexFunc[T]

// IndexReader provides live read-only access. Results have no defined order.
// Index returns objects sharing at least one term with the supplied object.
type IndexReader[K comparable, T any] interface {
	StoreReader[K, T]
	ByIndex(name, value string) ([]T, error)
	IndexKeys(name, value string) ([]K, error)
	Index(name string, obj T) ([]T, error)
	ListIndexFuncValues(name string) ([]string, error)
}

// Indexer maintains secondary indexes in the same critical section as objects.
// AddIndexers backfills all existing objects or leaves the store unchanged.
type Indexer[K comparable, T any] interface {
	Store[K, T]
	IndexReader[K, T]
	AddIndexers(indexers Indexers[T]) error
}

// NewIndexer creates an indexed store. Index functions are fixed once added.
func NewIndexer[K comparable, T any](key KeyFunc[K, T], indexers Indexers[T]) (Indexer[K, T], error) {
	s, err := newStore(key, indexers)
	if err != nil {
		return nil, err
	}
	return s, nil
}

// membership keeps old terms available even for ID-only deletes.
type index[K comparable, T any] struct {
	fn         IndexFunc[T]
	buckets    map[string]map[K]struct{}
	membership map[K][]string
}

func (i *index[K, T]) replace(id K, terms []string) {
	if slices.Equal(i.membership[id], terms) {
		return
	}
	for _, term := range i.membership[id] {
		ids := i.buckets[term]
		delete(ids, id)
		if len(ids) == 0 {
			delete(i.buckets, term)
		}
	}
	delete(i.membership, id)
	if len(terms) == 0 {
		return
	}
	i.membership[id] = terms
	for _, term := range terms {
		ids := i.buckets[term]
		if ids == nil {
			ids = make(map[K]struct{})
			i.buckets[term] = ids
		}
		ids[id] = struct{}{}
	}
}

func (s *store[K, T]) AddIndexers(indexers Indexers[T]) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	pending := make(map[string]*index[K, T], len(indexers))
	for name, fn := range indexers {
		if name == "" || fn == nil {
			return errors.New("cache: index name and function required")
		}
		if _, exists := s.indices[name]; exists {
			return fmt.Errorf("cache: duplicate index %q", name)
		}
		idx := &index[K, T]{fn: fn, buckets: make(map[string]map[K]struct{}), membership: make(map[K][]string)}
		for id, obj := range s.items {
			values, err := fn(obj)
			if err != nil {
				return fmt.Errorf("cache: index %q key %v: %w", name, id, err)
			}
			idx.replace(id, slices.Clone(values))
		}
		pending[name] = idx
	}
	maps.Copy(s.indices, pending)
	return nil
}

func (s *store[K, T]) lookup(name string) (*index[K, T], error) {
	idx, ok := s.indices[name]
	if !ok {
		return nil, fmt.Errorf("cache: unknown index %q", name)
	}
	return idx, nil
}

func (s *store[K, T]) ByIndex(name, value string) ([]T, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	idx, err := s.lookup(name)
	if err != nil {
		return nil, err
	}
	return s.objects(idx.buckets[value]), nil
}

func (s *store[K, T]) objects(ids map[K]struct{}) []T {
	items := make([]T, 0, len(ids))
	for id := range ids {
		items = append(items, s.items[id])
	}
	return items
}

func (s *store[K, T]) IndexKeys(name, value string) ([]K, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	idx, err := s.lookup(name)
	if err != nil {
		return nil, err
	}
	return slices.Collect(maps.Keys(idx.buckets[value])), nil
}

func (s *store[K, T]) Index(name string, obj T) ([]T, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	idx, err := s.lookup(name)
	if err != nil {
		return nil, err
	}
	terms, err := idx.fn(obj)
	if err != nil {
		return nil, fmt.Errorf("cache: index %q: %w", name, err)
	}
	ids := make(map[K]struct{})
	for _, term := range terms {
		maps.Copy(ids, idx.buckets[term])
	}
	return s.objects(ids), nil
}

func (s *store[K, T]) ListIndexFuncValues(name string) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	idx, err := s.lookup(name)
	if err != nil {
		return nil, err
	}
	return slices.Collect(maps.Keys(idx.buckets)), nil
}
