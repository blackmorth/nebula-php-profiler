package profile

import (
	"strings"
	"testing"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

// workerRequests sends requests of one process, each starting with the memory startOf(i).
func workerRequests(s *Store, pid uint32, n int, startOf func(i int) uint64) {
	for i := range n {
		id := uint64(pid)<<32 | uint64(i+1)
		s.Apply(&protocol.RequestBegin{RequestID: id, PID: pid, SAPI: "frankenphp", Method: "POST", URI: "/job", IntervalNs: 1_000_000, StartUnixNs: uint64(i+1) * 1e9})
		s.Apply(&protocol.Sample{RequestID: id, Weight: 1, Memory: startOf(i), Frames: []string{"{main}", "App\\Handler::handle"}})
		s.Apply(&protocol.Sample{RequestID: id, Weight: 1, Memory: startOf(i) + 300<<10, Frames: []string{"{main}", "App\\Handler::handle", "App\\Registry::remember", "array_merge"}})
		s.Apply(&protocol.RequestEnd{RequestID: id, WallNs: 2_000_000})
	}
}

func recommendationsOf(s *Store) map[string]Recommendation {
	got := map[string]Recommendation{}
	for _, r := range s.Recommendations(Selector{}) {
		got[r.ID] = r
	}
	return got
}

func TestAWorkerThatKeepsMemoryLeaks(t *testing.T) {
	s := NewStore(100)
	workerRequests(s, 7, 20, func(i int) uint64 { return 20<<20 + uint64(i)*256<<10 + uint64(i%2)*10<<10 })
	r, ok := recommendationsOf(s)["worker-memory-leak"]
	if !ok {
		t.Fatal("no leak reported")
	}
	if r.Severity != SeverityHigh || !strings.HasPrefix(r.Title, "Memory leaks in a worker: 256 KB more per request") ||
		!strings.Contains(r.Detail, "Once warmed up, process 7 starts each request with 256 KB more") || !strings.Contains(r.Detail, "Registry::remember (") {
		t.Errorf("%+v", r)
	}
}

func TestDebugModeKeepsMemoryToo(t *testing.T) {
	s := NewStore(100)
	workerRequests(s, 7, 20, func(i int) uint64 { return 20<<20 + uint64(i)*256<<10 })
	s.Apply(&protocol.Sample{RequestID: 7<<32 | 20, Weight: 1, Frames: []string{"{main}", "Symfony\\Component\\HttpKernel\\Debug\\TraceableEventDispatcher::dispatch"}})
	r := recommendationsOf(s)["worker-memory-leak"]
	if r.Severity != SeverityLow || !strings.Contains(r.Title, "debug mode: 256 KB") || !strings.Contains(r.Detail, "APP_DEBUG=0") {
		t.Errorf("debug mode may be all of it: %+v", r)
	}
}

func TestACacheWarmingUpIsNoLeak(t *testing.T) {
	s := NewStore(100)
	// Fills in the first requests, then steady.
	workerRequests(s, 7, 12, func(i int) uint64 { return 20<<20 + uint64(min(i, 2))*2<<20 })
	if r, ok := recommendationsOf(s)["worker-memory-leak"]; ok {
		t.Errorf("reported: %+v", r)
	}
	// Twenty requests over ten pages: each first visit loads classes and templates, the second adds nothing.
	s = NewStore(100)
	workerRequests(s, 7, 20, func(i int) uint64 { return 5<<20 + uint64(min(i, 9))*800<<10 })
	if r, ok := recommendationsOf(s)["worker-memory-leak"]; ok {
		t.Errorf("pages visited for the first time: %+v", r)
	}
	// A few KB per request over a long run.
	s = NewStore(1000)
	workerRequests(s, 7, 900, func(i int) uint64 { return 9<<20 + uint64(i)*3<<10 })
	if r, ok := recommendationsOf(s)["worker-memory-leak"]; ok {
		t.Errorf("too slow to matter: %+v", r)
	}
	s = NewStore(100)
	workerRequests(s, 8, 4, func(i int) uint64 { return 20<<20 + uint64(i)*1<<20 })
	if _, ok := recommendationsOf(s)["worker-memory-leak"]; ok {
		t.Error("judged from too few requests")
	}
}

func TestALeakIsSeenAcrossTheRestartOfItsWorker(t *testing.T) {
	s := NewStore(100)
	// FrankenPHP starts a worker afresh after a number of requests, in the same process.
	workerRequests(s, 7, 60, func(i int) uint64 {
		if i < 12 {
			return 30<<20 + uint64(i)*256<<10
		}
		return 4<<20 + uint64(i-12)*256<<10
	})
	r, ok := recommendationsOf(s)["worker-memory-leak"]
	if !ok || !strings.HasPrefix(r.Title, "Memory leaks in a worker: 256 KB more per request") {
		t.Errorf("%v %+v", ok, r)
	}
}

func TestARequestThatKeepsWhatItLoads(t *testing.T) {
	s := NewStore(10)
	s.Apply(&protocol.RequestBegin{RequestID: 1, SAPI: "cli", URI: "bin/console app:import", IntervalNs: 1_000_000})
	s.Apply(&protocol.Sample{RequestID: 1, Weight: 1, Memory: 10 << 20, Frames: []string{"{main}"}})
	s.Apply(&protocol.Sample{RequestID: 1, Weight: 1, Memory: 90 << 20, Frames: []string{"{main}", "App\\Import::row"}})
	s.Apply(&protocol.Sample{RequestID: 1, Weight: 1, Memory: 1 << 20, Frames: []string{"{main}"}}) // freed at the end
	s.Apply(&protocol.RequestEnd{RequestID: 1, WallNs: 5e9})
	s.Apply(&protocol.RequestBegin{RequestID: 2, SAPI: "fpm-fcgi", Method: "GET", URI: "/", IntervalNs: 1_000_000})
	s.Apply(&protocol.Sample{RequestID: 2, Weight: 1, Memory: 2 << 20, Frames: []string{"{main}"}})
	s.Apply(&protocol.Sample{RequestID: 2, Weight: 1, Memory: 20 << 20, Frames: []string{"{main}"}})
	s.Apply(&protocol.RequestEnd{RequestID: 2, WallNs: 2e6})
	r := recommendationsOf(s)["memory-growth"]
	if r.Title != "Memory grows by 80.0 MB during a request" || !strings.HasPrefix(r.Detail, "bin/console app:import goes from 10.0 MB to 90.0 MB of memory in 5.00 s.") {
		t.Errorf("%+v", r)
	}
	timeline, _ := s.Timeline(1, false)
	if timeline.Samples[1].Memory != 90<<20 {
		t.Errorf("timeline memory: %+v", timeline.Samples)
	}
}
