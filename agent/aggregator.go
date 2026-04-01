package main

import (
    "sync"
)

type Aggregator struct {
    mu     sync.Mutex
    counts map[uint64]uint64
}

func NewAggregator() *Aggregator {
    return &Aggregator{
        counts: make(map[uint64]uint64),
    }
}

func (a *Aggregator) Add(ev NebulaEvent) {
    a.mu.Lock()
    a.counts[ev.StackHash]++
    a.mu.Unlock()
}

func (a *Aggregator) Snapshot() map[uint64]uint64 {
    a.mu.Lock()
    defer a.mu.Unlock()

    out := make(map[uint64]uint64, len(a.counts))
    for k, v := range a.counts {
        out[k] = v
    }
    return out
}
