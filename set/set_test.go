package set_test

import (
	"sync"
	"testing"

	"github.com/ZetaMat-AI/zetakit/set"
)

func TestMixedOperations(t *testing.T) {
	var a set.Set[int]
	a.Add(1, 2, 2)
	b := set.NewSync(2, 3)
	if !set.Equal(set.Intersection(a, b), set.New(2)) ||
		!set.Equal(set.Difference(a, b), set.New(1)) ||
		!set.Equal(set.Union(a, b), set.New(1, 2, 3)) {
		t.Fatal("unexpected result for ordinary and concurrent sets")
	}
	clone := a.Clone()
	clone.Remove(1)
	if !a.Contains(1) || clone.Contains(1) {
		t.Fatal("clone shares storage")
	}
}

func TestSyncSetSnapshot(t *testing.T) {
	var s set.SyncSet[int]
	s.Add(-1)
	snapshot := s.All()
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			s.Add(i)
			if !set.Equal(&s, &s) {
				t.Error("self-comparison must use one snapshot")
			}
		})
	}
	wg.Wait()
	for v := range snapshot {
		if v != -1 {
			t.Fatalf("snapshot contains a later update: %d", v)
		}
		s.Remove(v)
	}
	if s.Len() != 32 || s.Contains(-1) {
		t.Fatal("unexpected membership after concurrent updates")
	}
}
