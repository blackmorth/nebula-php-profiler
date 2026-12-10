// The call tree: every path of frames from the root, with the time spent under it.

package profile

import "sort"

// Node is a call tree node; times are inclusive unless named Self.
type Node struct {
	Name      string `json:"name"`
	WallNs    uint64 `json:"wall_ns"`
	SelfNs    uint64 `json:"self_ns"`
	CPUNs     uint64 `json:"cpu_ns"`
	SelfCPUNs uint64 `json:"self_cpu_ns"`
	Samples   uint64 `json:"samples"`
	// Memory gained while the function (with what it called, or alone for Self) ran; see Stack.MemBytes.
	MemBytes     uint64  `json:"mem_bytes"`
	SelfMemBytes uint64  `json:"self_mem_bytes"`
	Children     []*Node `json:"children,omitempty"`

	id   uint32 // number of Name, see childByID
	byID map[uint32]*Node
}

// Past this many children a node indexes them by name; below, comparing names one by one is faster.
const nodeIndexFrom = 16

// childByID finds or adds the child of a name numbered by Store.nameID, comparing numbers rather than names.
func (n *Node) childByID(id uint32, name string) *Node {
	if n.byID != nil {
		if c, ok := n.byID[id]; ok {
			return c
		}
	} else {
		for _, c := range n.Children {
			if c.id == id {
				return c
			}
		}
	}
	c := &Node{Name: name, id: id}
	n.Children = append(n.Children, c)
	switch {
	case n.byID != nil:
		n.byID[id] = c
	case len(n.Children) > nodeIndexFrom:
		n.byID = make(map[uint32]*Node, 2*len(n.Children))
		for _, other := range n.Children {
			n.byID[other.id] = other
		}
	}
	return c
}

func (n *Node) sortChildren() {
	sort.Slice(n.Children, func(i, j int) bool {
		if n.Children[i].WallNs != n.Children[j].WallNs {
			return n.Children[i].WallNs > n.Children[j].WallNs
		}
		return n.Children[i].Name < n.Children[j].Name
	})
	for _, c := range n.Children {
		c.sortChildren()
	}
}

// Profile is the call tree of the selected requests.
type Profile struct {
	Requests  int    `json:"requests"`
	WallNs    uint64 `json:"wall_ns"`    // measured by the probe, finished requests only
	SampledNs uint64 `json:"sampled_ns"` // covered by samples, the root of the tree
	CPUNs     uint64 `json:"cpu_ns"`
	Tree      *Node  `json:"tree"`
}

func (s *Store) Profile(sel Selector) Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	root := &Node{Name: "all"}
	p := Profile{Tree: root}
	var sums pathSums
	for _, r := range s.selected(sel) {
		p.Requests++
		p.WallNs += r.WallNs
		p.CPUNs += r.CPUNs
		for _, st := range r.stacks {
			ids, hash := s.frameIDs(st), st.idsHash
			if sel.GroupLibraries {
				ids, hash = s.groupedFrameIDs(st), st.groupedIDsHash
			}
			sums.add(ids, hash, st.Ticks*r.IntervalNs, st.CPUNs, st.Samples, st.MemBytes)
		}
	}
	for _, sum := range sums.paths {
		root.WallNs += sum.wallNs
		root.CPUNs += sum.cpuNs
		root.Samples += sum.samples
		root.MemBytes += sum.mem
		node := root
		for _, id := range sum.ids {
			node = node.childByID(id, s.nameOf[id])
			node.WallNs += sum.wallNs
			node.CPUNs += sum.cpuNs
			node.Samples += sum.samples
			node.MemBytes += sum.mem
		}
		node.SelfNs += sum.wallNs
		node.SelfCPUNs += sum.cpuNs
		node.SelfMemBytes += sum.mem
	}
	p.SampledNs = root.WallNs
	root.sortChildren()
	return p
}
