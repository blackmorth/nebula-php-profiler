// The collapsed-stack export, the input of flamegraph.pl and speedscope.

package profile

import (
	"fmt"
	"io"
	"sort"
	"strings"
)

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
