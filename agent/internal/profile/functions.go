// The Functions view: sampled and counted time per function.

package profile

import (
	"sort"
)

// Function sums the time of one function over the selected requests. Sampled fields come from the
// stacks; the counted ones from the observer (nebula.call_stats), when it ran.
type Function struct {
	Name          string `json:"name"`
	SelfNs        uint64 `json:"self_ns"`
	InclusiveNs   uint64 `json:"inclusive_ns"`
	SelfCPUNs     uint64 `json:"self_cpu_ns"`
	Calls         uint64 `json:"calls"`
	CountedWallNs uint64 `json:"counted_wall_ns"`
	CountedSelfNs uint64 `json:"counted_self_ns"`
	MaxCallNs     uint64 `json:"max_call_ns"`
	Memory        int64  `json:"memory"`
	// Sampled memory gained, see Stack.MemBytes.
	SelfMemBytes      uint64 `json:"self_mem_bytes"`
	InclusiveMemBytes uint64 `json:"inclusive_mem_bytes"`
}

// Functions ranks functions by sampled self time, then by counted time.
func (s *Store) Functions(sel Selector) []Function {
	s.mu.Lock()
	defer s.mu.Unlock()
	type entry struct {
		Function
		lastPath int // 1 + the index of the path that last added to InclusiveNs
	}
	// By name number (see Store.nameID): an array index rather than a hash of the name, per frame.
	var byID []*entry
	get := func(id uint32) *entry {
		for int(id) >= len(byID) {
			byID = append(byID, nil)
		}
		f := byID[id]
		if f == nil {
			f = &entry{Function: Function{Name: s.nameOf[id]}}
			byID[id] = f
		}
		return f
	}
	var sums pathSums
	for _, r := range s.selected(sel) {
		for _, st := range r.stacks {
			if len(st.Frames) > 0 {
				sums.add(s.frameIDs(st), st.idsHash, st.Ticks*r.IntervalNs, st.CPUNs, st.Samples, st.MemBytes)
			}
		}
		for _, c := range r.calls {
			f := get(s.nameID(c.Name))
			f.Calls += c.Calls
			f.CountedWallNs += c.WallNs
			f.CountedSelfNs += c.SelfNs
			f.MaxCallNs = max(f.MaxCallNs, c.MaxNs)
			f.Memory += c.Memory
		}
	}
	for n, sum := range sums.paths {
		leaf := get(sum.ids[len(sum.ids)-1])
		leaf.SelfNs += sum.wallNs
		leaf.SelfCPUNs += sum.cpuNs
		leaf.SelfMemBytes += sum.mem
		// A recursive function appears several times in a stack but spends the time once.
		for _, id := range sum.ids {
			if f := get(id); f.lastPath != n+1 {
				f.lastPath = n + 1
				f.InclusiveNs += sum.wallNs
				f.InclusiveMemBytes += sum.mem
			}
		}
	}
	out := []Function{}
	for _, f := range byID {
		if f != nil {
			out = append(out, f.Function)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.SelfNs != b.SelfNs {
			return a.SelfNs > b.SelfNs
		}
		if a.CountedSelfNs != b.CountedSelfNs {
			return a.CountedSelfNs > b.CountedSelfNs
		}
		return a.Name < b.Name
	})
	return out
}
