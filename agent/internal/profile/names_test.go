package profile

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

// When the name table starts afresh (past maxInternedNames), the stacks already held are renumbered: the views
// give what they gave before.
func TestViewsSurviveTheNameTableStartingAfresh(t *testing.T) {
	s := NewStore(10)
	s.Apply(&protocol.RequestBegin{RequestID: 1, IntervalNs: 1_000_000, Method: "GET", URI: "/"})
	s.Apply(&protocol.Sample{RequestID: 1, Weight: 2, Frames: []string{"{main}", "App\\Kernel::handle", "Vendor\\A\\B::c", "Vendor\\A\\D::e", "Vendor\\A\\F::g", "App\\Repo::find"}})
	s.Apply(&protocol.Sample{RequestID: 1, Weight: 1, Frames: []string{"{main}", "App\\Kernel::handle", "fib", "fib"}})
	s.Apply(&protocol.CallStats{RequestID: 1, Entries: []protocol.CallStat{{Name: "fib", Calls: 7}}})
	functions, tree, grouped := s.Functions(Selector{}), s.Profile(Selector{}), s.Profile(Selector{GroupLibraries: true})

	s.mu.Lock()
	s.resetNames()
	s.nameID("something else") // the old numbers now name other things
	s.mu.Unlock()

	if got := s.Functions(Selector{}); !reflect.DeepEqual(got, functions) {
		t.Errorf("functions after the reset:\n got %+v\nwant %+v", got, functions)
	}
	// As the API returns them: the numbers inside the nodes change, what they name does not.
	asJSON := func(p Profile) string { b, _ := json.Marshal(p); return string(b) }
	if got := s.Profile(Selector{}); asJSON(got) != asJSON(tree) {
		t.Errorf("call tree after the reset:\n got %s\nwant %s", asJSON(got), asJSON(tree))
	}
	if got := s.Profile(Selector{GroupLibraries: true}); asJSON(got) != asJSON(grouped) {
		t.Errorf("grouped call tree after the reset:\n got %s\nwant %s", asJSON(got), asJSON(grouped))
	}
}
