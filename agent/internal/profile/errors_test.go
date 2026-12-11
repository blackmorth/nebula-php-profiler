package profile

import (
	"slices"
	"testing"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

// errorRequest records a finished request that raised the given error sites, its frames named.
func errorRequest(s *Store, id uint64, sites ...protocol.ErrorSite) {
	s.Apply(&protocol.RequestBegin{RequestID: id, SAPI: "fpm-fcgi", Method: "GET", URI: "/cart", IntervalNs: 1_000_000})
	s.Apply(&protocol.Frames{RequestID: id, Entries: []protocol.Frame{{ID: 0, Name: "App\\Cart::total"}, {ID: 1, Name: "{main}"}}})
	s.Apply(&protocol.Errors{RequestID: id, Entries: sites})
	s.Apply(&protocol.RequestEnd{RequestID: id, WallNs: 10_000_000})
}

var (
	deprecation = protocol.ErrorSite{Kind: protocol.ErrorKindPHP, Type: 8192, Count: 150, Message: "Creation of dynamic property",
		File: "/app/src/Cart.php", Line: 42, Frames: []uint32{0, 1}}
	warning = protocol.ErrorSite{Kind: protocol.ErrorKindPHP, Type: 2, Count: 1, Message: "Undefined array key \"qty\"",
		File: "/app/src/Cart.php", Line: 50, Frames: []uint32{0, 1}}
	thrown = protocol.ErrorSite{Kind: protocol.ErrorKindException, Count: 6, Message: "App\\OutOfStock: sku 42",
		File: "/app/src/Stock.php", Line: 9, Frames: []uint32{0, 1}}
)

func TestErrorsAreGatheredByPlaceAcrossRequests(t *testing.T) {
	s := NewStore(10)
	errorRequest(s, 1, deprecation, warning, thrown)
	errorRequest(s, 2, deprecation, protocol.ErrorSite{Kind: protocol.ErrorKindLeftOut, Count: 7})
	report := s.Errors(Selector{})
	if len(report.Groups) != 3 || report.LeftOut != 7 {
		t.Fatalf("groups %d, left out %d", len(report.Groups), report.LeftOut)
	}
	// The most serious first: the warning, then the exception, then the deprecation.
	levels := []string{report.Groups[0].Level, report.Groups[1].Level, report.Groups[2].Level}
	if !slices.Equal(levels, []string{LevelWarning, LevelException, LevelDeprecated}) {
		t.Errorf("order: %v", levels)
	}
	d := report.Groups[2]
	if d.Count != 300 || d.Requests != 2 || d.MaxPerRequest != 150 || d.Type != "E_DEPRECATED" {
		t.Errorf("deprecation: %+v", d)
	}
	if d.Origin != "App\\Cart::total" || !slices.Equal(d.Stack, []string{"App\\Cart::total", "{main}"}) {
		t.Errorf("stack: %v, origin %q", d.Stack, d.Origin)
	}
	if report.Groups[1].Type != "App\\OutOfStock" {
		t.Errorf("exception class: %q", report.Groups[1].Type)
	}
}

func TestRequestListCountsErrorsAndMarksAFatalOne(t *testing.T) {
	s := NewStore(10)
	errorRequest(s, 1, warning, thrown, protocol.ErrorSite{Kind: protocol.ErrorKindPHP, Type: 1, Count: 1,
		Message: "Allowed memory size exhausted", File: "/app/a.php", Line: 3})
	got := s.Requests("", 10)[0]
	if got.Errors != 2 || got.Exceptions != 6 || !got.Fatal {
		t.Errorf("summary: errors %d, exceptions %d, fatal %v", got.Errors, got.Exceptions, got.Fatal)
	}
}

func TestErrorsAreRecommendedAway(t *testing.T) {
	s := NewStore(10)
	errorRequest(s, 1, deprecation, warning, thrown, protocol.ErrorSite{Kind: protocol.ErrorKindPHP, Type: 1, Count: 1,
		Message: "Uncaught Error: Call to undefined function f()\nStack trace:\n#0 {main}", File: "/app/a.php", Line: 3})
	found := map[string]Recommendation{}
	for _, r := range s.Recommendations(Selector{}) {
		found[r.ID] = r
	}
	if r := found["fatal-error"]; r.Severity != SeverityHigh || r.Title != "Fatal error: Uncaught Error: Call to undefined function f()" {
		t.Errorf("fatal: %+v", r)
	}
	if r := found["deprecations"]; r.Severity != SeverityMedium || r.Title != "150 deprecations per request" {
		t.Errorf("deprecations: %+v", r)
	}
	if r := found["php-warnings"]; r.Title != "1.0 PHP warnings and notices per request" {
		t.Errorf("warnings: %+v", r)
	}
	if r := found["exception-loop"]; r.Title != "App\\OutOfStock thrown up to 6 times in one request" {
		t.Errorf("exception loop: %+v", r)
	}
}

func TestErrorSitesSurviveARestart(t *testing.T) {
	s := NewStore(10)
	errorRequest(s, 1, deprecation)
	restored := fromSaved(toSaved(s.requests[1]))
	if len(restored.errorSites) != 1 || restored.errorSites[0].Count != 150 {
		t.Errorf("restored: %+v", restored.errorSites)
	}
}
