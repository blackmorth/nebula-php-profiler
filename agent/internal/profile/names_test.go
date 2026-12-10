package profile

import (
	"encoding/json"
	"hash/maphash"
	"reflect"
	"strings"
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

func TestSameFrames(t *testing.T) {
	st := &Stack{Frames: []string{"{main}", "App\\Kernel::handle"}}
	for raw, want := range map[string]bool{
		protocol.StackKey([]string{"{main}", "App\\Kernel::handle"}):         true,
		protocol.StackKey([]string{"{main}"}):                                false, // a prefix
		protocol.StackKey([]string{"{main}", "App\\Kernel::handle", "more"}): false, // longer
		protocol.StackKey([]string{"{main}", "App\\Kernel::handlE"}):         false,
		protocol.StackKey([]string{"{main}App\\Kernel::handle"}):             false, // same bytes, other split
		protocol.StackKey([]string{"{main}", "App\\Kernel::handle"})[:5]:     false, // truncated
		"": false,
	} {
		if got := st.sameFrames([]byte(raw)); got != want {
			t.Errorf("sameFrames(%q) = %v, want %v", raw, got, want)
		}
	}
}

// Two stacks of one hash (forced here) are told apart by their frames.
func TestStacksOfOneHashStayApart(t *testing.T) {
	r := &Request{stackIndex: map[uint64]*Stack{}}
	a := &Stack{Frames: []string{"{main}", "a"}}
	b := &Stack{Frames: []string{"{main}", "b"}}
	r.addStack(a, 7)
	r.addStack(b, 7)
	find := func(frames []string) *Stack {
		raw := []byte(protocol.StackKey(frames))
		st := r.stackIndex[7]
		for st != nil && !st.sameFrames(raw) {
			st = st.next
		}
		return st
	}
	if find(a.Frames) != a || find(b.Frames) != b || find([]string{"{main}", "c"}) != nil || len(r.stacks) != 2 {
		t.Error("stacks of one hash mixed up")
	}
}

func TestFramesHashIsTheHashOfTheEncodedFrames(t *testing.T) {
	frames := []string{"{main}", "App\\Controller::index", "", strings.Repeat("x", 300)}
	if framesHash(frames) != maphash.String(stackSeed, protocol.StackKey(frames)) {
		t.Fatal("a loaded stack would not be found by the samples of its request")
	}
}
