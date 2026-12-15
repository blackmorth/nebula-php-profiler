package profile

import (
	"fmt"
	"os"
	"testing"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

// BenchmarkApplySample decodes and records samples of a framework-deep stack, as the listener does: the cost the
// agent pays for every sample of every profiled request.
func BenchmarkApplySample(b *testing.B) {
	frames := make([]string, 60)
	for i := range frames {
		frames[i] = fmt.Sprintf("Symfony\\Component\\HttpKernel\\Layer%d::handleSomething", i)
	}
	datagrams := make([][]byte, 8)
	for i := range datagrams {
		leaf := append(append([]string(nil), frames...), fmt.Sprintf("App\\Leaf%d::run", i))
		datagrams[i] = protocol.Encode(&protocol.Sample{RequestID: 1, Weight: 1, Frames: leaf})
	}
	s := NewStore(10)
	s.Apply(&protocol.RequestBegin{RequestID: 1, Method: "GET", URI: "/"})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		msg, err := protocol.Decode(datagrams[i%len(datagrams)])
		if err != nil {
			b.Fatal(err)
		}
		s.Apply(msg)
	}
}

// benchStore holds 200 finished requests of 300 distinct framework-deep stacks each. The frames are of real
// libraries: the recommendations compare them with the functions of their rules, which made-up names leave at once.
func benchStore(b *testing.B) *Store {
	libraries := []string{"Symfony\\Component\\HttpKernel", "Doctrine\\ORM", "Twig", "Symfony\\Bridge\\Doctrine", "Doctrine\\DBAL"}
	s := NewStore(500)
	for id := uint64(1); id <= 200; id++ {
		// Without an interval the samples stand for no time, and most recommendations are skipped.
		s.Apply(&protocol.RequestBegin{RequestID: id, Method: "GET", URI: fmt.Sprintf("/page/%d", id%5), IntervalNs: 1_000_000})
		for i := 0; i < 300; i++ {
			frames := []string{"{main}"}
			for d := 0; d < 40; d++ {
				frames = append(frames, fmt.Sprintf("%s\\Service%d::call%d", libraries[d%len(libraries)], d, (i>>(d%8))%4))
			}
			frames = append(frames, fmt.Sprintf("App\\Leaf::run%d", i))
			s.Apply(&protocol.Sample{RequestID: id, Weight: 1, CPUNs: uint64(i) * 1000, Memory: uint64(i) * 64, Frames: frames})
		}
		s.Apply(&protocol.RequestEnd{RequestID: id, WallNs: 300_000_000})
	}
	return s
}

func BenchmarkViews(b *testing.B) {
	s := benchStore(b)
	views := map[string]func(){
		"Profile":         func() { s.Profile(Selector{}) },
		"ProfileGrouped":  func() { s.Profile(Selector{GroupLibraries: true}) },
		"Functions":       func() { s.Functions(Selector{}) },
		"Recommendations": func() { s.Recommendations(Selector{}) },
		"Requests":        func() { s.Requests(Selector{}, 100) },
		"Endpoints":       func() { s.Endpoints() },
	}
	for name, view := range views {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				view()
			}
		})
	}
}

func BenchmarkSave(b *testing.B) {
	s := benchStore(b)
	r := s.requests[1]
	for i := 0; i < 20000; i++ { // a timeline as long as it may be
		r.timeline = append(r.timeline, TimelinePoint{OffsetNs: uint64(i) * 1e6, Weight: 1, Stack: r.timeline[i%len(r.timeline)].Stack})
	}
	dir := b.TempDir()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := writeSaved(dir, toSaved(r)); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	if info, err := os.Stat(savedPath(dir, 1)); err == nil {
		b.ReportMetric(float64(info.Size()), "bytes")
	}
}

func BenchmarkLoad(b *testing.B) {
	s := benchStore(b)
	dir := b.TempDir()
	if err := writeSaved(dir, toSaved(s.requests[1])); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := readSaved(savedPath(dir, 1)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkIO groups the events of 50 requests of 2000 queries each, half of them a loop (N+1).
func BenchmarkIO(b *testing.B) {
	s := NewStore(100)
	for id := uint64(1); id <= 50; id++ {
		s.Apply(&protocol.RequestBegin{RequestID: id, Method: "GET", URI: "/list"})
		s.Apply(&protocol.Frames{RequestID: id, Entries: []protocol.Frame{{ID: 0, Name: "{main}"}, {ID: 1, Name: "App\\Controller::list"}, {ID: 2, Name: "Doctrine\\DBAL\\Connection::executeQuery"}}})
		events := make([]protocol.Event, 0, 2000)
		for i := 0; i < 2000; i++ {
			label := fmt.Sprintf("SELECT * FROM author WHERE id = %d AND name = 'x%d'", i, i)
			if i%2 == 0 {
				label = "SELECT name FROM post WHERE author_id = ?"
			}
			events = append(events, protocol.Event{Kind: protocol.KindSQL, OffsetNs: uint64(i) * 1000, DurationNs: 50_000, Label: label, Frames: []uint32{2, 1, 0}})
		}
		s.Apply(&protocol.Events{RequestID: id, Entries: events})
		s.Apply(&protocol.RequestEnd{RequestID: id, WallNs: 100_000_000})
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.IO(Selector{})
	}
}

// BenchmarkLoadDir reads back 200 saved profiles, as the agent does when it starts.
func BenchmarkLoadDir(b *testing.B) {
	s := benchStore(b)
	dir := b.TempDir()
	for _, r := range s.requests {
		if err := writeSaved(dir, toSaved(r)); err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if n, err := NewStore(500).load(dir); err != nil || n != 200 {
			b.Fatal(n, err)
		}
	}
}
