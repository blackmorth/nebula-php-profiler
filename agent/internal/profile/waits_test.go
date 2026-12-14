package profile

import (
	"strings"
	"testing"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

// commandRun is a script of 1 s that starts a command with proc_open and spends waitTicks ms below the frames wait.
func commandRun(wait []string, waitTicks uint32, events ...protocol.Event) map[string]Recommendation {
	s := NewStore(10)
	s.Apply(&protocol.RequestBegin{RequestID: 1, SAPI: "cli", URI: "bin/sign", IntervalNs: 1_000_000})
	s.Apply(&protocol.Sample{RequestID: 1, Weight: 1000 - waitTicks, Frames: []string{"{main}"}})
	s.Apply(&protocol.Sample{RequestID: 1, Weight: waitTicks, Frames: append([]string{"{main}", "App\\Gpg::run"}, wait...)})
	s.Apply(&protocol.Frames{RequestID: 1, Entries: []protocol.Frame{{ID: 0, Name: "App\\Gpg::run"}}})
	start := protocol.Event{Kind: protocol.KindExec, DurationNs: 500_000, Label: "gpg --sign", Frames: []uint32{0}}
	s.Apply(&protocol.Events{RequestID: 1, Entries: append(events, start)})
	s.Apply(&protocol.RequestEnd{RequestID: 1, WallNs: 1_000_000_000})
	return recommendationsOf(s)
}

func TestWaitingForTheEndOfACommandCounts(t *testing.T) {
	r, ok := commandRun([]string{"proc_close"}, 800)["exec"]
	if !ok || r.Severity != SeverityHigh || r.ImpactNs != 800_500_000 || !strings.Contains(r.Detail, "Gpg::run") {
		t.Errorf("proc_open returns at once, proc_close waits: %+v", r)
	}
	if r, ok := commandRun([]string{"proc_close"}, 10)["exec"]; ok {
		t.Errorf("1%% of the time is not a problem: %+v", r)
	}
}

func TestSymfonyProcessWaitsForItsCommandRatherThanSleeping(t *testing.T) {
	sleeps := protocol.Event{Kind: protocol.KindSleep, DurationNs: 700_000_000, Label: "usleep", Frames: []uint32{0}}
	got := commandRun([]string{"Symfony\\Component\\Process\\Process::wait", "usleep"}, 700, sleeps)
	if r, ok := got["sleep"]; ok {
		t.Errorf("not a pause of the application: %+v", r)
	}
	if _, ok := got["exec"]; !ok {
		t.Errorf("the command is what takes the time: %+v", got)
	}
}

func TestWritesGetTheirOwnAdvice(t *testing.T) {
	for query, advice := range map[string][2]string{
		"SELECT * FROM area WHERE id = 1":         {"JOIN", "EXPLAIN"},
		"INSERT INTO area (id) VALUES (1)":        {"several VALUES", "one transaction"},
		"update area set name = 'a' where id = 1": {"several VALUES", "one transaction"},
	} {
		s := NewStore(10)
		s.Apply(&protocol.RequestBegin{RequestID: 1, SAPI: "fpm-fcgi", Method: "GET", URI: "/", IntervalNs: 1_000_000})
		var events []protocol.Event
		for range 6 {
			events = append(events, protocol.Event{Kind: protocol.KindSQL, DurationNs: 150_000_000, Label: query})
		}
		s.Apply(&protocol.Events{RequestID: 1, Entries: events})
		s.Apply(&protocol.RequestEnd{RequestID: 1, WallNs: 1_000_000_000})
		for _, r := range s.Recommendations(Selector{}) {
			for _, one := range append(r.Related, r) {
				if one.ID == "loop-sql-1" && !strings.Contains(one.Fix, advice[0]) || one.ID == "slow-query" && !strings.Contains(one.Fix, advice[1]) {
					t.Errorf("%s: %s advises %q", query, one.ID, one.Fix)
				}
			}
		}
	}
}

func TestOriginWithoutTheApplicationNamespace(t *testing.T) {
	stack := []string{"Doctrine\\DBAL\\Driver\\PDOStatement::execute", "Doctrine\\DBAL\\Connection::fetchAssoc",
		"Concrete\\Core\\Page\\Page::populatePage", "Concrete\\Core\\Http\\Dispatcher::dispatch", "{main}"}
	if got := originOf(stack, map[string]bool{"App": true}); got != "Concrete\\Core\\Page\\Page::populatePage" {
		t.Errorf("the code that asks for the query, not the library that runs it: %s", got)
	}
}

func TestAFewExceptionsInALongRunAreNotALoop(t *testing.T) {
	loops := func(ticks uint32) bool {
		s := NewStore(10)
		s.Apply(&protocol.RequestBegin{RequestID: 1, SAPI: "cli", URI: "vendor/bin/phpunit", IntervalNs: 1_000_000})
		s.Apply(&protocol.Sample{RequestID: 1, Weight: ticks, Frames: []string{"{main}"}})
		s.Apply(&protocol.Errors{RequestID: 1, Entries: []protocol.ErrorSite{
			{Kind: protocol.ErrorKindException, Count: 8, Message: "App\\Refused: no", File: "/app/a.php", Line: 3}}})
		s.Apply(&protocol.RequestEnd{RequestID: 1, WallNs: uint64(ticks) * 1_000_000})
		_, found := recommendationsOf(s)["exception-loop"]
		return found
	}
	if !loops(50) {
		t.Error("8 exceptions in a page of 50 ms are a loop")
	}
	if loops(10_000) {
		t.Error("8 exceptions in a run of 10 s are nothing")
	}
}
