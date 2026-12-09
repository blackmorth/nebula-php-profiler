package profile

import (
	"fmt"
	"io"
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

	index map[string]*Node
}

func (n *Node) child(name string) *Node {
	if c, ok := n.index[name]; ok {
		return c
	}
	if n.index == nil {
		n.index = map[string]*Node{}
	}
	c := &Node{Name: name}
	n.index[name] = c
	n.Children = append(n.Children, c)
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
func (s *Store) Profile(sel Selector) Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	root := &Node{Name: "all"}
	p := Profile{Tree: root}
	for _, r := range s.selected(sel) {
		p.Requests++
		p.WallNs += r.WallNs
		p.CPUNs += r.CPUNs
		for _, st := range r.stacks {
			wall := st.Ticks * r.IntervalNs
			root.WallNs += wall
			root.CPUNs += st.CPUNs
			root.Samples += st.Samples
			root.MemBytes += st.MemBytes
			frames := st.Frames
			if sel.GroupLibraries {
				frames = groupLibraries(frames, s.appNamespaces)
			}
			node := root
			for _, frame := range frames {
				node = node.child(frame)
				node.WallNs += wall
				node.CPUNs += st.CPUNs
				node.Samples += st.Samples
				node.MemBytes += st.MemBytes
			}
			node.SelfNs += wall
			node.SelfCPUNs += st.CPUNs
			node.SelfMemBytes += st.MemBytes
		}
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
	byName := map[string]*Function{}
	get := func(name string) *Function {
		f := byName[name]
		if f == nil {
			f = &Function{Name: name}
			byName[name] = f
		}
		return f
	}
	for _, r := range s.selected(sel) {
		for _, st := range r.stacks {
			if len(st.Frames) == 0 {
				continue
			}
			wall := st.Ticks * r.IntervalNs
			leaf := get(st.Frames[len(st.Frames)-1])
			leaf.SelfNs += wall
			leaf.SelfCPUNs += st.CPUNs
			leaf.SelfMemBytes += st.MemBytes
			// A recursive function appears several times in a stack but spends the time once.
			seen := map[string]bool{}
			for _, frame := range st.Frames {
				if !seen[frame] {
					seen[frame] = true
					f := get(frame)
					f.InclusiveNs += wall
					f.InclusiveMemBytes += st.MemBytes
				}
			}
		}
		for _, c := range r.calls {
			f := get(c.Name)
			f.Calls += c.Calls
			f.CountedWallNs += c.WallNs
			f.CountedSelfNs += c.SelfNs
			f.MaxCallNs = max(f.MaxCallNs, c.MaxNs)
			f.Memory += c.Memory
		}
	}
	out := make([]Function, 0, len(byName))
	for _, f := range byName {
		out = append(out, *f)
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
