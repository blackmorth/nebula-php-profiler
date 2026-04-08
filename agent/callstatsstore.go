package main

import (
	"sort"
	"sync"
)

// CallStatsStore accumule les call stats de plusieurs requêtes.
// Indexé par request_id pour pouvoir répondre "les call stats de la requête X".
type CallStatsStore struct {
	mu      sync.Mutex
	byReqID map[uint64][]CallStatSnapshot // request_id → stats
	order   []uint64                      // ordre d'insertion (LRU)
	maxReqs int

	// agrégat global toutes requêtes confondues
	global map[string]*globalStat
}

type globalStat struct {
	CallCount     uint64
	TotalWallNs   uint64
	TotalCpuNs    uint64
	MaxWallNs     uint64
	TotalMemDelta int64
}

func NewCallStatsStore() *CallStatsStore {
	return &CallStatsStore{
		byReqID: make(map[uint64][]CallStatSnapshot),
		order:   make([]uint64, 0, 256),
		maxReqs: 500,
		global:  make(map[string]*globalStat),
	}
}

func (s *CallStatsStore) Add(requestID uint64, stats []CallStatSnapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.byReqID[requestID] = stats
	s.order = append(s.order, requestID)
	if len(s.order) > s.maxReqs {
		delete(s.byReqID, s.order[0])
		s.order = s.order[1:]
	}

	// Mettre à jour l'agrégat global
	for _, st := range stats {
		g, ok := s.global[st.Name]
		if !ok {
			g = &globalStat{}
			s.global[st.Name] = g
		}
		g.CallCount += st.CallCount
		g.TotalWallNs += uint64(st.TotalWallMs * 1e6)
		g.TotalCpuNs += uint64(st.TotalCpuMs * 1e6)
		if uint64(st.MaxWallMs*1e6) > g.MaxWallNs {
			g.MaxWallNs = uint64(st.MaxWallMs * 1e6)
		}
		g.TotalMemDelta += int64(st.MemDeltaKB * 1024)
	}
}

func (s *CallStatsStore) GetByRequest(requestID uint64) []CallStatSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byReqID[requestID]
}

// GlobalTop retourne les N fonctions les plus appelées (ou les plus lentes).
func (s *CallStatsStore) GlobalTop(n int, sortBy string) []CallStatSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]CallStatSnapshot, 0, len(s.global))
	for name, g := range s.global {
		avg := float64(0)
		if g.CallCount > 0 {
			avg = float64(g.TotalWallNs) / float64(g.CallCount) / 1e6
		}
		ratio := float64(0)
		if g.TotalWallNs > 0 {
			ratio = float64(g.TotalCpuNs) / float64(g.TotalWallNs)
		}
		out = append(out, CallStatSnapshot{
			Name:         name,
			CallCount:    g.CallCount,
			TotalWallMs:  float64(g.TotalWallNs) / 1e6,
			TotalCpuMs:   float64(g.TotalCpuNs) / 1e6,
			AvgWallMs:    avg,
			MaxWallMs:    float64(g.MaxWallNs) / 1e6,
			MemDeltaKB:   float64(g.TotalMemDelta) / 1024,
			CpuWallRatio: ratio,
		})
	}

	switch sortBy {
	case "calls":
		sort.Slice(out, func(i, j int) bool { return out[i].CallCount > out[j].CallCount })
	case "avg_wall":
		sort.Slice(out, func(i, j int) bool { return out[i].AvgWallMs > out[j].AvgWallMs })
	case "total_cpu":
		sort.Slice(out, func(i, j int) bool { return out[i].TotalCpuMs > out[j].TotalCpuMs })
	default: // total_wall
		sort.Slice(out, func(i, j int) bool { return out[i].TotalWallMs > out[j].TotalWallMs })
	}

	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out
}
