package main

import (
	"sync"
)

type Aggregator struct {
	mu      sync.Mutex
	counts  map[string]uint64
	samples map[string]uint64
	total   uint64
	lastTs  uint64
	hasLast bool
}

func NewAggregator() *Aggregator {
	return &Aggregator{
		counts:  make(map[string]uint64),
		samples: make(map[string]uint64),
	}
}

func (a *Aggregator) Add(ev NebulaEvent) {
	a.mu.Lock()
	defer a.mu.Unlock()

	stack := ev.StackString()
	if stack == "" {
		stack = "unknown:0"
	}

	const fallbackDelta = uint64(1_000_000)    // 1ms
	const maxTrustedDelta = uint64(50_000_000) // 50ms

	delta := fallbackDelta
	if a.hasLast && ev.Ts > a.lastTs {
		delta = ev.Ts - a.lastTs
	}
	if delta > maxTrustedDelta {
		// Large gaps usually mean idle time between requests; don't attribute
		// that wall time to a single stack sample.
		delta = fallbackDelta
	}

	a.lastTs = ev.Ts
	a.hasLast = true

	// Keep only full stacks in the aggregate map. Prefix/inclusive views can be
	// reconstructed later without double-counting at ingest time.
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
