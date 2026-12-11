package profile

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

func TestProfilesOutliveARestart(t *testing.T) {
	dir := t.TempDir()
	stop := make(chan struct{})
	defer close(stop)

	first := NewStore(10)
	if err := first.Persist(dir, time.Hour, stop); err != nil {
		t.Fatal(err)
	}
	first.Apply(&protocol.RequestBegin{RequestID: 7, Method: "GET", URI: "/posts", IntervalNs: 1_000_000})
	first.Apply(&protocol.Sample{RequestID: 7, Weight: 3, Memory: 2 << 20, Frames: []string{"{main}", "App\\Controller::list"}})
	first.Apply(&protocol.Sample{RequestID: 7, Weight: 1, Memory: 3 << 20, Frames: []string{"{main}"}})
	first.Apply(&protocol.Frames{RequestID: 7, Entries: []protocol.Frame{{ID: 0, Name: "App\\Controller::list"}}})
	first.Apply(&protocol.Events{RequestID: 7, Entries: []protocol.Event{{Kind: protocol.KindSQL, Label: "SELECT 1", Frames: []uint32{0}}}})
	first.Apply(&protocol.Metrics{RequestID: 7, Entries: []protocol.Metric{{Name: "emails.sent", Value: 2}}})
	first.Apply(&protocol.RequestBegin{RequestID: 8, Method: "GET", URI: "/running"})
	first.SaveFinished()
	if _, err := os.Stat(filepath.Join(dir, "8"+savedSuffix)); !os.IsNotExist(err) {
		t.Fatalf("a running request must not be saved yet: %v", err)
	}
	first.Apply(&protocol.RequestEnd{RequestID: 7, WallNs: 3_000_000, Status: 200})
	first.SaveFinished()

	second := NewStore(10)
	if err := second.Persist(dir, time.Hour, stop); err != nil {
		t.Fatal(err)
	}
	got, ok := second.Request(7)
	if !ok || !got.Done || got.Endpoint != "GET /posts" || got.WallNs != 3_000_000 || got.Queries != 1 {
		t.Fatalf("reloaded request: %+v (found %v)", got, ok)
	}
	if got.StartMemory != 2<<20 || got.EndMemory != 3<<20 {
		t.Errorf("reloaded memory: %d → %d", got.StartMemory, got.EndMemory)
	}
	if timeline, _ := second.Timeline(7, false); timeline.Samples[1].Memory != 3<<20 {
		t.Errorf("reloaded timeline memory: %+v", timeline.Samples)
	}
	if got.Metrics["emails.sent"] != 2 {
		t.Errorf("reloaded counters: %v", got.Metrics)
	}
	if tree := second.Profile(Selector{IDs: []uint64{7}}).Tree; tree.WallNs != 4_000_000 {
		t.Errorf("reloaded samples: tree wall %d", tree.WallNs)
	}
	if io := second.IO(Selector{IDs: []uint64{7}}); len(io.Events) != 1 || io.Events[0].Origin != "App\\Controller::list" {
		t.Errorf("reloaded events: %+v", io.Events)
	}

	second.Reset()
	if files, _ := filepath.Glob(filepath.Join(dir, "*"+savedSuffix)); len(files) != 0 {
		t.Errorf("Reset must remove the saved files, left %v", files)
	}
}

func TestEvictionRemovesTheFile(t *testing.T) {
	dir := t.TempDir()
	stop := make(chan struct{})
	defer close(stop)
	s := NewStore(1)
	if err := s.Persist(dir, time.Hour, stop); err != nil {
		t.Fatal(err)
	}
	s.Apply(&protocol.RequestBegin{RequestID: 1})
	s.Apply(&protocol.RequestEnd{RequestID: 1})
	s.SaveFinished()
	s.Apply(&protocol.RequestBegin{RequestID: 2})
	if _, err := os.Stat(filepath.Join(dir, "1"+savedSuffix)); !os.IsNotExist(err) {
		t.Errorf("the evicted request's file must be gone: %v", err)
	}
}
