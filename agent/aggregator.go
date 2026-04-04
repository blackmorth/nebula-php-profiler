package main

import (
	"strings"
	"sync"
)

type Aggregator struct {
	mu      sync.Mutex
	counts  map[string]uint64
	lastTs  uint64
	hasLast bool
}

func NewAggregator() *Aggregator {
	return &Aggregator{
		counts: make(map[string]uint64),
	}
}

func (a *Aggregator) Add(ev NebulaEvent) {
	a.mu.Lock()
	defer a.mu.Unlock()

	stack := ev.StackString()
	if stack == "" {
		stack = "unknown:0"
	}

	delta := uint64(1_000_000) // 1ms fallback
	if a.hasLast && ev.Ts > a.lastTs {
		delta = ev.Ts - a.lastTs
	}

	a.lastTs = ev.Ts
	a.hasLast = true

	frames := strings.Split(stack, "->")
	for i := range frames {
		path := strings.Join(frames[:i+1], "->")
		a.counts[path] += delta
	}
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
