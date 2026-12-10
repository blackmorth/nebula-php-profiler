package profile

import (
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// FormatID writes a request id as a string: ids hold the pid in their high half and exceed the integers
// JavaScript represents exactly.
func FormatID(id uint64) string { return strconv.FormatUint(id, 10) }

// ParseID reads an id written by FormatID.
func ParseID(s string) (uint64, error) { return strconv.ParseUint(s, 10, 64) }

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

// Profile merges the stacks of the selected requests into one tree, rooted at a synthetic node.
// pathSums adds up stacks of the same frames. The same frames recur in every request of an endpoint: summed
// first, each distinct path is walked once instead of once per request.
type pathSums struct {
	byHash map[uint64]*pathSum
	paths  []*pathSum
}

type pathSum struct {
	ids                         []uint32
	wallNs, cpuNs, samples, mem uint64
	next                        *pathSum // of the same hash
}

// pathHash hashes frame numbers (FNV-1a over whole numbers), once per stack and numbering: see Stack.idsHash.
func pathHash(ids []uint32) uint64 {
	hash := uint64(len(ids))
	for _, id := range ids {
		hash = (hash ^ uint64(id)) * 0x100000001b3
	}
	return hash
}

func (ps *pathSums) add(ids []uint32, hash, wallNs, cpuNs, samples, mem uint64) {
	if ps.byHash == nil {
		ps.byHash = map[uint64]*pathSum{}
	}
	sum := ps.byHash[hash]
	for sum != nil && !slices.Equal(sum.ids, ids) {
		sum = sum.next
	}
	if sum == nil {
		sum = &pathSum{ids: ids, next: ps.byHash[hash]}
		ps.byHash[hash] = sum
		ps.paths = append(ps.paths, sum)
	}
	sum.wallNs += wallNs
	sum.cpuNs += cpuNs
	sum.samples += samples
	sum.mem += mem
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

// foldedFrame keeps the separators of the folded format out of frame names.
var foldedFrame = strings.NewReplacer(";", ":", " ", "_", "\n", "_")

// WriteCollapsed writes the stacks in the folded format of flamegraph.pl, speedscope and others:
// "frame;frame;frame microseconds" per line.
func (s *Store) WriteCollapsed(w io.Writer, sel Selector) error {
	s.mu.Lock()
	lines := map[string]uint64{}
	for _, r := range s.selected(sel) {
		for _, st := range r.stacks {
			frames := make([]string, len(st.Frames))
			for i, f := range st.Frames {
				frames[i] = foldedFrame.Replace(f)
			}
			lines[strings.Join(frames, ";")] += st.Ticks * r.IntervalNs / 1000
		}
	}
	s.mu.Unlock()

	keys := make([]string, 0, len(lines))
	for k := range lines {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if lines[k] == 0 {
			continue
		}
		if _, err := fmt.Fprintf(w, "%s %d\n", k, lines[k]); err != nil {
			return err
		}
	}
	return nil
}

// libraryOf is the first namespace segment of a frame ("Doctrine" for "Doctrine\DBAL\Connection::executeQuery"),
// or "" for what belongs to no library: global functions, PHP's own classes, {main}, includes, closures.
func libraryOf(frame string) string {
	if strings.HasPrefix(frame, "{") || strings.HasPrefix(frame, "include ") {
		return ""
	}
	if i := strings.IndexByte(frame, '\\'); i > 0 {
		if j := strings.Index(frame, "::"); j < 0 || i < j {
			return frame[:i]
		}
	}
	return ""
}

// groupedFrames are the frames of st through groupLibraries, worked out once per stack and set of application
// namespaces.
func (s *Store) groupedFrames(st *Stack) []string {
	if st.groupedOfApp != s.appVersion {
		st.grouped = groupLibraries(st.Frames, s.appNamespaces)
		st.groupedOfApp = s.appVersion
	}
	return st.grouped
}

// groupedFrameIDs number the frames of groupedFrames, worked out once per stack and numbering.
func (s *Store) groupedFrameIDs(st *Stack) []uint32 {
	grouped := s.groupedFrames(st)
	if st.groupedIDsGen != s.namesGen || st.groupedIDsOfApp != st.groupedOfApp {
		st.groupedIDs = st.groupedIDs[:0]
		for _, f := range grouped {
			st.groupedIDs = append(st.groupedIDs, s.nameID(f))
		}
		st.groupedIDsHash = pathHash(st.groupedIDs)
		st.groupedIDsGen, st.groupedIDsOfApp = s.namesGen, st.groupedOfApp
	}
	return st.groupedIDs
}

// groupLibraries replaces each run of three or more consecutive library frames (namespaced code outside the
// application's namespaces, whatever the library) by its first frame, a frame naming the libraries crossed,
// and its last frame. The way into the libraries and the way out stay visible (Kernel::handle … the
// controller, a template … the next template, Repository::findBy … the query); the plumbing in between,
// which differs from request to request and splits the graph, does not.
func groupLibraries(frames []string, app map[string]bool) []string {
	isLibrary := func(frame string) bool {
		lib := libraryOf(frame)
		return lib != "" && !app[lib]
	}
	out := make([]string, 0, len(frames))
	for i := 0; i < len(frames); {
		j := i + 1
		for isLibrary(frames[i]) && j < len(frames) && isLibrary(frames[j]) {
			j++
		}
		if j-i < 3 {
			out = append(out, frames[i:j]...)
			i = j
			continue
		}
		var libs []string
		for _, f := range frames[i:j] {
			if lib := libraryOf(f); len(libs) == 0 || libs[len(libs)-1] != lib {
				libs = append(libs, lib)
			}
		}
		out = append(out, frames[i], strings.Join(libs, " › ")+" …", frames[j-1])
		i = j
	}
	return out
}
