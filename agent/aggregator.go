package main

import (
	"sync"
)

type Aggregator struct {
	mu      sync.Mutex
	counts  map[string]uint64
	samples map[string]uint64
	total   uint64

	// FIX: lastTs indexé par StackHash plutôt que global.
	// Avec plusieurs workers FPM, des events de requêtes différentes
	// s'entrelacent dans le ring. Un lastTs global attribue le delta entre
	// la fin d'une requête A et le début d'une requête B à la stack de B,
	// faussant les mesures wall-time.
	lastTs map[uint64]uint64
}

func NewAggregator() *Aggregator {
	return &Aggregator{
		counts:  make(map[string]uint64),
		samples: make(map[string]uint64),
		lastTs:  make(map[uint64]uint64),
	}
}

func (a *Aggregator) Add(ev NebulaEvent) {
	a.mu.Lock()
	defer a.mu.Unlock()

	stack := ev.StackString()
	if stack == "" {
		stack = "unknown:0"
	}

	// FIX: signaler dans le label les stacks tronquées pour ne pas les agréger
	// silencieusement avec des stacks complètes de même préfixe.
	if ev.IsTruncated() {
		stack += " [truncated]"
	}

	const fallbackDelta = uint64(1_000_000)    // 1ms
	const maxTrustedDelta = uint64(50_000_000) // 50ms

	delta := fallbackDelta
	if last, ok := a.lastTs[ev.StackHash]; ok && ev.Ts > last {
		delta = ev.Ts - last
	}
	if delta > maxTrustedDelta {
		delta = fallbackDelta
	}

	a.lastTs[ev.StackHash] = ev.Ts

	a.counts[stack] += delta
	a.samples[stack]++
	a.total++
}

func (a *Aggregator) Snapshot() map[string]uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()

	out := make(map[string]uint64, len(a.counts))
	for k, v := range a.counts {
		out[k] = v
	}
	return out
}

func (a *Aggregator) SampleStats() (uint64, map[string]uint64) {
	a.mu.Lock()
	defer a.mu.Unlock()

	out := make(map[string]uint64, len(a.samples))
	for k, v := range a.samples {
		out[k] = v
	}
	return a.total, out
}
