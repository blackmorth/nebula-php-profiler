package main

import (
	"sync"
	"time"
)

// RequestProfile accumule les métriques d'une requête individuelle.
// Chaque requête PHP (identifiée par RequestID) a son propre profil.
type RequestProfile struct {
	RequestID  uint64
	URI        string
	StartTs    uint64
	EndTs      uint64
	Samples    uint64
	WallNs     uint64
	CpuNs      uint64 // cpu_ns du dernier sample (valeur cumulée depuis RINIT)
	PeakMemory uint64
	Stacks     map[string]uint64 // wall-time par stack
}

// EndpointStats agrège les métriques de toutes les requêtes sur un URI.
type EndpointStats struct {
	URI          string
	RequestCount uint64
	TotalWallNs  uint64
	TotalCpuNs   uint64
	PeakMemory   uint64
	Stacks       map[string]uint64
}

type Aggregator struct {
	mu sync.Mutex

	// agrégat global (wall-time par stack, toutes requêtes confondues)
	counts  map[string]uint64
	samples map[string]uint64
	total   uint64

	// delta CPU par stack_hash (pour calculer cpu-time par frame)
	cpuCounts map[string]uint64
	lastCpuNs map[uint64]uint64 // stack_hash → dernier cpu_ns vu

	// delta wall par stack_hash
	lastWallTs map[uint64]uint64

	// mémoire peak par stack
	memPeak map[string]uint64

	// profils par requête (fenêtre glissante : dernières N requêtes)
	requestProfiles map[uint64]*RequestProfile
	requestOrder    []uint64 // ordre d'insertion pour éviction LRU
	maxRequests     int

	// stats par endpoint
	endpoints map[string]*EndpointStats

	// compteur de drops lu depuis le ring
	DroppedTotal uint64

	// horodatage du dernier reset (pour calculer le taux de drop)
	lastReset time.Time
}

func NewAggregator() *Aggregator {
	return &Aggregator{
		counts:          make(map[string]uint64),
		samples:         make(map[string]uint64),
		cpuCounts:       make(map[string]uint64),
		lastCpuNs:       make(map[uint64]uint64),
		lastWallTs:      make(map[uint64]uint64),
		memPeak:         make(map[string]uint64),
		requestProfiles: make(map[uint64]*RequestProfile),
		requestOrder:    make([]uint64, 0, 256),
		maxRequests:     500,
		endpoints:       make(map[string]*EndpointStats),
		lastReset:       time.Now(),
	}
}

func (a *Aggregator) Add(ev NebulaEvent) {
	a.mu.Lock()
	defer a.mu.Unlock()

	stack := ev.StackString()
	if stack == "" {
		stack = "unknown:0"
	}
	if ev.IsTruncated() {
		stack += " [truncated]"
	}

	uri := ev.URIString()
	if uri == "" {
		uri = "unknown"
	}

	// ── deltas wall-time ────────────────────────────────────────────
	const fallback = uint64(1_000_000)    // 1ms
	const maxTrusted = uint64(50_000_000) // 50ms

	wallDelta := fallback
	if last, ok := a.lastWallTs[ev.StackHash]; ok && ev.Ts > last {
		d := ev.Ts - last
		if d <= maxTrusted {
			wallDelta = d
		}
	}
	a.lastWallTs[ev.StackHash] = ev.Ts

	// ── deltas CPU-time ─────────────────────────────────────────────
	// cpu_ns est cumulatif depuis RINIT → le delta entre deux samples
	// de la même requête donne le CPU consommé sur cet intervalle.
	cpuDelta := uint64(0)
	if lastCpu, ok := a.lastCpuNs[ev.StackHash]; ok && ev.CpuNs > lastCpu {
		cpuDelta = ev.CpuNs - lastCpu
		if cpuDelta > maxTrusted {
			cpuDelta = 0 // probablement changement de requête
		}
	}
	a.lastCpuNs[ev.StackHash] = ev.CpuNs

	// ── agrégat global ──────────────────────────────────────────────
	a.counts[stack] += wallDelta
	a.cpuCounts[stack] += cpuDelta
	a.samples[stack]++
	a.total++

	// ── mémoire peak par stack ──────────────────────────────────────
	if ev.MemoryBytes > a.memPeak[stack] {
		a.memPeak[stack] = ev.MemoryBytes
	}

	// ── profil par requête ──────────────────────────────────────────
	rp, exists := a.requestProfiles[ev.RequestID]
	if !exists {
		rp = &RequestProfile{
			RequestID: ev.RequestID,
			URI:       uri,
			StartTs:   ev.Ts,
			Stacks:    make(map[string]uint64),
		}
		a.requestProfiles[ev.RequestID] = rp
		a.requestOrder = append(a.requestOrder, ev.RequestID)
		// éviction LRU si on dépasse la fenêtre
		if len(a.requestOrder) > a.maxRequests {
			oldest := a.requestOrder[0]
			a.requestOrder = a.requestOrder[1:]
			delete(a.requestProfiles, oldest)
		}
	}
	rp.EndTs = ev.Ts
	rp.WallNs += wallDelta
	rp.CpuNs = ev.CpuNs // valeur absolue depuis RINIT
	rp.Samples++
	rp.Stacks[stack] += wallDelta
	if ev.MemoryBytes > rp.PeakMemory {
		rp.PeakMemory = ev.MemoryBytes
	}

	// ── stats par endpoint ──────────────────────────────────────────
	ep, epExists := a.endpoints[uri]
	if !epExists {
		ep = &EndpointStats{
			URI:    uri,
			Stacks: make(map[string]uint64),
		}
		a.endpoints[uri] = ep
	}
	ep.TotalWallNs += wallDelta
	ep.TotalCpuNs += cpuDelta
	ep.Stacks[stack] += wallDelta
	if ev.MemoryBytes > ep.PeakMemory {
		ep.PeakMemory = ev.MemoryBytes
	}
}

// FinalizeRequest est appelé quand l'agent détecte qu'une requête est terminée
// (changement de RequestID sur le même URI) — incrémente le compteur.
func (a *Aggregator) FinalizeRequest(requestID uint64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if rp, ok := a.requestProfiles[requestID]; ok {
		if ep, ok := a.endpoints[rp.URI]; ok {
			ep.RequestCount++
		}
	}
}

// UpdateDropped synchronise le compteur de drops depuis le ring.
func (a *Aggregator) UpdateDropped(total uint64) {
	a.mu.Lock()
	a.DroppedTotal = total
	a.mu.Unlock()
}

// Reset vide l'agrégat (appelé périodiquement pour fenêtre glissante).
func (a *Aggregator) Reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.counts = make(map[string]uint64)
	a.samples = make(map[string]uint64)
	a.cpuCounts = make(map[string]uint64)
	a.lastCpuNs = make(map[uint64]uint64)
	a.lastWallTs = make(map[uint64]uint64)
	a.memPeak = make(map[string]uint64)
	a.requestProfiles = make(map[uint64]*RequestProfile)
	a.requestOrder = a.requestOrder[:0]
	a.endpoints = make(map[string]*EndpointStats)
	a.total = 0
	a.lastReset = time.Now()
}

// ── snapshots ────────────────────────────────────────────────────────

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

type FullSnapshot struct {
	WallCounts   map[string]uint64
	CpuCounts    map[string]uint64
	MemPeak      map[string]uint64
	Requests     []*RequestProfile
	Endpoints    map[string]*EndpointStats
	TotalSamples uint64
	DroppedTotal uint64
	SinceMs      int64
}

func (a *Aggregator) FullSnapshot() FullSnapshot {
	a.mu.Lock()
	defer a.mu.Unlock()

	wall := make(map[string]uint64, len(a.counts))
	for k, v := range a.counts {
		wall[k] = v
	}

	cpu := make(map[string]uint64, len(a.cpuCounts))
	for k, v := range a.cpuCounts {
		cpu[k] = v
	}

	mem := make(map[string]uint64, len(a.memPeak))
	for k, v := range a.memPeak {
		mem[k] = v
	}

	reqs := make([]*RequestProfile, 0, len(a.requestProfiles))
	for _, rp := range a.requestProfiles {
		reqs = append(reqs, rp)
	}

	eps := make(map[string]*EndpointStats, len(a.endpoints))
	for k, v := range a.endpoints {
		eps[k] = v
	}

	return FullSnapshot{
		WallCounts:   wall,
		CpuCounts:    cpu,
		MemPeak:      mem,
		Requests:     reqs,
		Endpoints:    eps,
		TotalSamples: a.total,
		DroppedTotal: a.DroppedTotal,
		SinceMs:      time.Since(a.lastReset).Milliseconds(),
	}
}
