package profile

import (
	"strings"
	"testing"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

func TestRecommendations(t *testing.T) {
	s := NewStore(10)
	s.Apply(&protocol.RequestBegin{RequestID: 1, SAPI: "fpm-fcgi", Method: "GET", URI: "/", IntervalNs: 1_000_000})
	s.Apply(&protocol.Facts{RequestID: 1, Entries: []protocol.Fact{{Key: "opcache", Value: "off"}, {Key: "xdebug.mode", Value: "debug"}}})
	s.Apply(&protocol.Sample{RequestID: 1, Weight: 60, Frames: []string{"{main}", "App\\Controller::index"}})
	s.Apply(&protocol.Sample{RequestID: 1, Weight: 20, Frames: []string{"{main}", "Composer\\Autoload\\ClassLoader::loadClass", "Composer\\Autoload\\ClassLoader::findFile"}})
	s.Apply(&protocol.Sample{RequestID: 1, Weight: 20, Frames: []string{"{main}", "Symfony\\Component\\HttpKernel\\Debug\\TraceableEventDispatcher::dispatch"}})
	s.Apply(&protocol.Frames{RequestID: 1, Entries: []protocol.Frame{{ID: 0, Name: "App\\Controller::index"}}})
	var events []protocol.Event
	for i := 0; i < 25; i++ {
		events = append(events, protocol.Event{Kind: protocol.KindSQL, DurationNs: 100_000, Label: "SELECT * FROM author WHERE id = 1", Frames: []uint32{0}})
	}
	for i := 0; i < 3; i++ {
		events = append(events, protocol.Event{Kind: protocol.KindHTTP, DurationNs: 1_000_000, Status: 404, Label: "http://minio/cache/a.jpg", Frames: []uint32{0}})
	}
	s.Apply(&protocol.Events{RequestID: 1, Entries: events})
	s.Apply(&protocol.RequestEnd{RequestID: 1, WallNs: 100_000_000})

	got := map[string]Recommendation{}
	for _, r := range s.Recommendations(Selector{}) {
		got[r.ID] = r
	}
	for _, id := range []string{"opcache-off", "xdebug", "composer-autoload", "symfony-debug", "loop-sql-1", "http-failing"} {
		if _, ok := got[id]; !ok {
			t.Errorf("missing recommendation %s; got %v", id, got)
		}
	}
	if r := got["loop-sql-1"]; r.Severity != "high" || !strings.Contains(r.Title, "25 times") || !strings.Contains(r.Title, "Controller::index") {
		t.Errorf("loop: %+v", r)
	}
	if r := got["http-failing"]; !strings.Contains(r.Detail, "404 × 3") {
		t.Errorf("failing HTTP: %+v", r)
	}
	if list := s.Recommendations(Selector{}); list[0].Severity != "high" {
		t.Errorf("the most serious come first: %+v", list[0])
	}
}

func TestMemoryIsChargedToTheStackThatAllocated(t *testing.T) {
	s := NewStore(10)
	s.Apply(&protocol.RequestBegin{RequestID: 1, IntervalNs: 1_000_000})
	s.Apply(&protocol.Sample{RequestID: 1, Weight: 1, Memory: 1000, Frames: []string{"{main}", "boot"}})
	s.Apply(&protocol.Sample{RequestID: 1, Weight: 1, Memory: 5000, Frames: []string{"{main}", "load"}})
	s.Apply(&protocol.Sample{RequestID: 1, Weight: 1, Memory: 3000, Frames: []string{"{main}", "free"}})
	s.Apply(&protocol.Sample{RequestID: 1, Weight: 1, Memory: 3500, Frames: []string{"{main}", "load"}})
	tree := s.Profile(Selector{}).Tree
	if tree.MemBytes != 4500 {
		t.Errorf("total gained: %d, want 4500", tree.MemBytes)
	}
	for _, c := range tree.Children[0].Children {
		if c.Name == "load" && c.SelfMemBytes != 4500 {
			t.Errorf("load gained %d, want 4500", c.SelfMemBytes)
		}
		if c.Name == "free" && c.SelfMemBytes != 0 {
			t.Errorf("free gained %d, want 0", c.SelfMemBytes)
		}
	}
	tl, _ := s.Timeline(1, false)
	if len(tl.Samples) != 4 || len(tl.Stacks) != 3 || tl.Samples[3].Stack != tl.Samples[1].Stack {
		t.Errorf("timeline: %+v", tl)
	}
}

func TestNoSamplesUnderAnUnsafeJITIsExplained(t *testing.T) {
	s := NewStore(10)
	s.Apply(&protocol.RequestBegin{RequestID: 1, SAPI: "fpm-fcgi", Method: "GET", URI: "/", IntervalNs: 1_000_000})
	s.Apply(&protocol.Facts{RequestID: 1, Entries: []protocol.Fact{
		{Key: "samples", Value: "off: opcache.jit"}, {Key: "opcache", Value: "on"}, {Key: "opcache.jit", Value: "function"}}})
	s.Apply(&protocol.RequestEnd{RequestID: 1, WallNs: 10_000_000})
	for _, r := range s.Recommendations(Selector{}) {
		if r.ID == "jit-no-samples" {
			if !strings.Contains(r.Title, "opcache.jit=function") {
				t.Errorf("title: %q", r.Title)
			}
			return
		}
	}
	t.Error("a profile without samples under the function JIT must say why")
}

func TestTinySharesAreNotZero(t *testing.T) {
	for v, want := range map[float64]string{0: "0%", 0.0004: "under 1%", 0.006: "1%", 0.25: "25%"} {
		if got := pct(v); got != want {
			t.Errorf("pct(%v) = %q, want %q", v, got, want)
		}
	}
}
