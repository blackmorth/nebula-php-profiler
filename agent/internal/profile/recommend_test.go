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
	for _, id := range []string{"opcache-off", "xdebug", "composer-autoload", "symfony-debug", "loop-sql-1", "http-not-found"} {
		if _, ok := got[id]; !ok {
			t.Errorf("missing recommendation %s; got %v", id, got)
		}
	}
	if r := got["loop-sql-1"]; r.Severity != "high" || !strings.Contains(r.Title, "25 times") || !strings.Contains(r.Title, "Controller::index") {
		t.Errorf("loop: %+v", r)
	}
	if list := s.Recommendations(Selector{}); list[0].Severity != "high" {
		t.Errorf("the most serious come first: %+v", list[0])
	}
}

func TestMissingFilesAreNotABrokenService(t *testing.T) {
	// Two requests: the answers must be named across a selection too, not only for a single request.
	recommend := func(statuses ...uint16) map[string]Recommendation {
		s := NewStore(10)
		for id := uint64(1); id <= 2; id++ {
			s.Apply(&protocol.RequestBegin{RequestID: id, SAPI: "fpm-fcgi", Method: "GET", URI: "/", IntervalNs: 1_000_000})
			var events []protocol.Event
			for _, status := range statuses {
				events = append(events, protocol.Event{Kind: protocol.KindHTTP, DurationNs: 1_000_000, Status: status, Label: "http://minio/cache/a.jpg"})
			}
			s.Apply(&protocol.Events{RequestID: id, Entries: events})
			s.Apply(&protocol.RequestEnd{RequestID: id, WallNs: 100_000_000})
		}
		got := map[string]Recommendation{}
		for _, r := range s.Recommendations(Selector{}) {
			got[r.ID] = r
		}
		return got
	}

	missing := recommend(404, 404)
	if r := missing["http-not-found"]; r.Severity != SeverityMedium || !strings.Contains(r.Title, "None of the 4 HTTP calls") {
		t.Errorf("only 404s: %+v", r)
	}
	if r, ok := missing["http-failing"]; ok {
		t.Errorf("only 404s is not a broken service: %+v", r)
	}

	broken := recommend(404, 503, 503, 1)
	if r := broken["http-failing"]; r.Severity != SeverityHigh || !strings.Contains(r.Detail, "503 × 4, no response × 2, 404 × 2") {
		t.Errorf("a broken service: %+v", r)
	}
	if r := recommend(404, 200); len(r["http-failing"].ID)+len(r["http-not-found"].ID) > 0 {
		t.Errorf("a file found: no recommendation, got %+v", r)
	}
}

func TestProblemsWithOneCauseAreOneRecommendation(t *testing.T) {
	s := NewStore(10)
	s.Apply(&protocol.RequestBegin{RequestID: 1, SAPI: "fpm-fcgi", Method: "GET", URI: "/", IntervalNs: 1_000_000})
	var events []protocol.Event
	for i := 0; i < 25; i++ {
		events = append(events, protocol.Event{Kind: protocol.KindHTTP, DurationNs: 1_000_000, Status: 404, Label: "http://minio/cache/12.jpg"})
	}
	s.Apply(&protocol.Events{RequestID: 1, Entries: events})
	thrown := func(line uint32, message string) protocol.ErrorSite {
		return protocol.ErrorSite{Kind: protocol.ErrorKindException, File: "/app/a.php", Line: line, Count: 25, Message: message}
	}
	s.Apply(&protocol.Errors{RequestID: 1, Entries: []protocol.ErrorSite{
		thrown(1, "GuzzleHttp\\Exception\\ClientException: Client error: `HEAD http://minio/cache/34.jpg?v=2` resulted in a `404 Not Found` response"),
		thrown(2, "Aws\\S3\\Exception\\S3Exception: Error executing \"HeadObject\" on \"http://minio/cache/12.jpg\"; AWS HTTP error"),
		thrown(3, "App\\NotHere: see http://other/cache/12.jpg"),
		thrown(4, "App\\NoUrl: nothing to see"),
	}})
	s.Apply(&protocol.RequestEnd{RequestID: 1, WallNs: 100_000_000})

	list := s.Recommendations(Selector{})
	var titles []string
	for _, r := range list {
		titles = append(titles, r.Title)
	}
	if len(list) != 3 {
		t.Fatalf("want the loop and the two unrelated exceptions, got %q", titles)
	}
	if list[0].ID != "loop-http-1" || len(list[0].Related) != 3 || list[0].Related[0].ID != "http-not-found" {
		t.Errorf("the loop gathers the 404s and their two exceptions: %+v", list[0])
	}
	for _, r := range list[1:] {
		if !strings.HasPrefix(r.Title, "App\\No") || len(r.Related) > 0 {
			t.Errorf("an exception about something else stays apart: %+v", r)
		}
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
