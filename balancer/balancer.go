// Package balancer selects one endpoint per RPC from a stable snapshot.
package balancer

import (
	"errors"
	"math"
	"sync"
)

const (
	// RoundRobin gives each instance one turn per cycle.
	RoundRobin = "round_robin"
	// Weighted selects instances proportionally to their configured weights.
	Weighted = "weighted_round_robin"
)

// Picker is safe for concurrent calls. The result indexes the original snapshot.
type Picker interface{ Pick() int }

// Validate rejects unsupported selection strategies.
func Validate(strategy string) error {
	switch strategy {
	case "", RoundRobin, Weighted:
		return nil
	default:
		return errors.New("balancer: unknown strategy")
	}
}

// New builds a picker for a nonempty list. Empty strategy selects round robin.
func New(strategy string, weights []float64) (Picker, error) {
	if err := Validate(strategy); err != nil {
		return nil, err
	}
	if len(weights) == 0 {
		return nil, errors.New("balancer: empty snapshot")
	}
	p := &picker{weights: make([]float64, len(weights)), current: make([]float64, len(weights))}
	for i, w := range weights {
		if w < 0 || math.IsNaN(w) || math.IsInf(w, 0) {
			return nil, errors.New("balancer: invalid weight")
		}
		if w == 0 {
			w = 1
		}
		p.weights[i] = w
		p.total += w
	}
	if math.IsInf(p.total, 0) {
		return nil, errors.New("balancer: total weight overflow")
	}
	p.weighted = strategy == Weighted
	return p, nil
}

type picker struct {
	mu               sync.Mutex
	next             int
	weighted         bool
	total            float64
	weights, current []float64
}

func (p *picker) Pick() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.weighted {
		result := p.next
		p.next = (p.next + 1) % len(p.weights)
		return result
	}
	// Smooth weighted round robin spreads higher weights across the cycle.
	best := 0
	for j, w := range p.weights {
		p.current[j] += w
		if p.current[j] > p.current[best] {
			best = j
		}
	}
	p.current[best] -= p.total
	return best
}
