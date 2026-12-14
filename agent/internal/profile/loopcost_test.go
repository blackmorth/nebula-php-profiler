package profile

import (
	"testing"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

func TestTheCostOfAQueryLoopIncludesTheORM(t *testing.T) {
	const page, find, execute = "App\\Page::show", "Doctrine\\ORM\\EntityRepository::find", "Doctrine\\DBAL\\Statement::execute"
	s := NewStore(10)
	s.Apply(&protocol.RequestBegin{RequestID: 1, SAPI: "fpm-fcgi", Method: "GET", URI: "/", IntervalNs: 1_000_000})
	s.Apply(&protocol.Sample{RequestID: 1, Weight: 40, Frames: []string{"{main}", page}})
	s.Apply(&protocol.Sample{RequestID: 1, Weight: 50, Frames: []string{"{main}", page, find, "Doctrine\\ORM\\Hydrator::hydrate"}})
	s.Apply(&protocol.Sample{RequestID: 1, Weight: 10, Frames: []string{"{main}", page, find, execute}})
	s.Apply(&protocol.Frames{RequestID: 1, Entries: []protocol.Frame{{ID: 0, Name: execute}, {ID: 1, Name: find}, {ID: 2, Name: page}}})
	var events []protocol.Event
	query := func(n int, sql string) {
		for range n {
			events = append(events, protocol.Event{Kind: protocol.KindSQL, DurationNs: 500_000, Label: sql, Frames: []uint32{0, 1, 2}})
		}
	}
	query(15, "SELECT * FROM author WHERE id = 1")
	query(5, "SELECT * FROM tag WHERE id = 1") // another loop through the same call
	s.Apply(&protocol.Events{RequestID: 1, Entries: events})
	s.Apply(&protocol.RequestEnd{RequestID: 1, WallNs: 100_000_000})
	got := recommendationsOf(s)
	if author, tag := got["loop-sql-1"].ImpactNs, got["loop-sql-2"].ImpactNs; author != 45_000_000 || tag != 15_000_000 {
		t.Errorf("60 ms below find(), shared 3 to 1: got %d and %d", author, tag)
	}
}

func TestManyQuickFileReadsInALongRunAreNotAProblem(t *testing.T) {
	reads := func(ticks uint32) bool {
		s := NewStore(10)
		s.Apply(&protocol.RequestBegin{RequestID: 1, SAPI: "cli", URI: "vendor/bin/phpunit", IntervalNs: 1_000_000})
		s.Apply(&protocol.Sample{RequestID: 1, Weight: ticks, Frames: []string{"{main}"}})
		var events []protocol.Event
		for range 100 {
			events = append(events, protocol.Event{Kind: protocol.KindFile, DurationNs: 20_000, Label: "/app/a.json"})
		}
		s.Apply(&protocol.Events{RequestID: 1, Entries: events})
		s.Apply(&protocol.RequestEnd{RequestID: 1, WallNs: uint64(ticks) * 1_000_000})
		_, found := recommendationsOf(s)["file-reads"]
		return found
	}
	if !reads(50) || reads(10_000) {
		t.Error("2 ms of reads count in a page of 50 ms, not in a run of 10 s")
	}
}

func TestLazyLoadingIsTheLoopOfItsQueries(t *testing.T) {
	const page, lazy = "App\\Page::show", "Doctrine\\ORM\\PersistentCollection::initialize"
	s := NewStore(10)
	s.Apply(&protocol.RequestBegin{RequestID: 1, SAPI: "fpm-fcgi", Method: "GET", URI: "/", IntervalNs: 1_000_000})
	s.Apply(&protocol.Sample{RequestID: 1, Weight: 90, Frames: []string{"{main}", page}})
	s.Apply(&protocol.Sample{RequestID: 1, Weight: 10, Frames: []string{"{main}", page, lazy}})
	s.Apply(&protocol.Frames{RequestID: 1, Entries: []protocol.Frame{{ID: 0, Name: lazy}, {ID: 1, Name: page}}})
	var events []protocol.Event
	for range 8 {
		events = append(events, protocol.Event{Kind: protocol.KindSQL, DurationNs: 500_000, Label: "SELECT * FROM tag WHERE id = 1", Frames: []uint32{0, 1}})
	}
	s.Apply(&protocol.Events{RequestID: 1, Entries: events})
	s.Apply(&protocol.RequestEnd{RequestID: 1, WallNs: 100_000_000})
	if list := s.Recommendations(Selector{}); len(list) != 1 || len(list[0].Related) != 1 {
		t.Errorf("one problem, seen from the queries and from Doctrine: %+v", list)
	}
}

func TestAColdFirstRequestIsNotTheUsualCost(t *testing.T) {
	const load = "Composer\\Autoload\\ClassLoader::findFile"
	s := NewStore(10)
	request := func(id uint64, page, autoload uint32) {
		s.Apply(&protocol.RequestBegin{RequestID: id, SAPI: "fpm-fcgi", Method: "GET", URI: "/", IntervalNs: 1_000_000})
		s.Apply(&protocol.Sample{RequestID: id, Weight: page, Frames: []string{"{main}", "App\\Page::show"}})
		if autoload > 0 {
			s.Apply(&protocol.Sample{RequestID: id, Weight: autoload, Frames: []string{"{main}", load}})
		}
		s.Apply(&protocol.RequestEnd{RequestID: id, WallNs: uint64(page+autoload) * 1_000_000})
	}
	request(1, 120, 80)
	for id := uint64(2); id <= 5; id++ {
		request(id, 10, 0)
	}
	if r, ok := recommendationsOf(s)["composer-autoload"]; ok {
		t.Errorf("only the first request loads classes: %+v", r)
	}
	for id := uint64(6); id <= 10; id++ {
		request(id, 9, 1)
	}
	if r := recommendationsOf(s)["composer-autoload"]; r.ImpactNs != 1_000_000 {
		t.Errorf("1 ms in the usual request, whatever the first took: %+v", r)
	}
}
