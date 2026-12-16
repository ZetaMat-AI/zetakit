package set

// Take one snapshot per distinct SyncSet without holding two locks at once.
// Other readers must stay stable for the duration of the operation.
func operands[T comparable](a, b Reader[T]) (Reader[T], Reader[T]) {
	if left, ok := a.(*SyncSet[T]); ok {
		a = left.Snapshot()
		if b == left {
			return a, a
		}
	}
	if right, ok := b.(*SyncSet[T]); ok {
		b = right.Snapshot()
	}
	return a, b
}

// Equal reports whether a and b contain the same elements.
func Equal[T comparable](a, b Reader[T]) bool {
	a, b = operands(a, b)
	if a.Len() != b.Len() {
		return false
	}
	for value := range a.All() {
		if !b.Contains(value) {
			return false
		}
	}
	return true
}

// Union returns an independent set containing the elements of either reader.
func Union[T comparable](a, b Reader[T]) Set[T] {
	a, b = operands(a, b)
	result := Set[T]{items: make(map[T]struct{}, max(a.Len(), b.Len()))}
	for value := range a.All() {
		result.Add(value)
	}
	for value := range b.All() {
		result.Add(value)
	}
	return result
}

// Intersection returns an independent set containing elements common to a and b.
func Intersection[T comparable](a, b Reader[T]) Set[T] {
	a, b = operands(a, b)
	if a.Len() > b.Len() {
		a, b = b, a
	}
	var result Set[T]
	for value := range a.All() {
		if b.Contains(value) {
			result.Add(value)
		}
	}
	return result
}

// Difference returns an independent set containing elements in a absent from b.
func Difference[T comparable](a, b Reader[T]) Set[T] {
	a, b = operands(a, b)
	var result Set[T]
	for value := range a.All() {
		if !b.Contains(value) {
			result.Add(value)
		}
	}
	return result
}
