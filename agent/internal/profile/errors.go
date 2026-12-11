package profile

import (
	"sort"
	"strings"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

// Levels of PHP errors, from the most to the least serious, as the API reports them.
const (
	LevelFatal      = "fatal"
	LevelWarning    = "warning"
	LevelException  = "exception"
	LevelNotice     = "notice"
	LevelDeprecated = "deprecated"
)

var levelRank = map[string]int{LevelFatal: 0, LevelWarning: 1, LevelException: 2, LevelNotice: 3, LevelDeprecated: 4}

// errorTypes names PHP's error constants and the level each one belongs to.
var errorTypes = map[uint16]struct{ name, level string }{
	1: {"E_ERROR", LevelFatal}, 2: {"E_WARNING", LevelWarning}, 4: {"E_PARSE", LevelFatal},
	8: {"E_NOTICE", LevelNotice}, 16: {"E_CORE_ERROR", LevelFatal}, 32: {"E_CORE_WARNING", LevelWarning},
	64: {"E_COMPILE_ERROR", LevelFatal}, 128: {"E_COMPILE_WARNING", LevelWarning}, 256: {"E_USER_ERROR", LevelFatal},
	512: {"E_USER_WARNING", LevelWarning}, 1024: {"E_USER_NOTICE", LevelNotice}, 2048: {"E_STRICT", LevelNotice},
	4096: {"E_RECOVERABLE_ERROR", LevelFatal}, 8192: {"E_DEPRECATED", LevelDeprecated},
	16384: {"E_USER_DEPRECATED", LevelDeprecated},
}

// ErrorGroup is a place where the selected requests raised errors or threw exceptions.
type ErrorGroup struct {
	Kind    string `json:"kind"`  // "error" or "exception"
	Level   string `json:"level"` // fatal, warning, exception, notice, deprecated
	Type    string `json:"type"`  // E_WARNING..., or the class of the exception
	Message string `json:"message"`
	File    string `json:"file"`
	Line    uint32 `json:"line"`
	Count   uint64 `json:"count"`
	// Requests counts the requests that raised it, MaxPerRequest the most times in one of them: a loop.
	Requests      int      `json:"requests"`
	MaxPerRequest uint32   `json:"max_per_request"`
	Origin        string   `json:"origin"`     // the application code that raised it, see originOf
	Stack         []string `json:"stack"`      // of the first one seen, innermost first
	RequestID     string   `json:"request_id"` // a request that raised it
}

// ErrorTotal counts the errors of one level.
type ErrorTotal struct {
	Level string `json:"level"`
	Count uint64 `json:"count"`
}

// ErrorReport is the errors view of the selected requests.
type ErrorReport struct {
	Totals []ErrorTotal `json:"totals"`
	Groups []ErrorGroup `json:"groups"`
	// LeftOut counts the errors of places past the probe's limit (100 per request): counted, not described.
	LeftOut uint64 `json:"left_out"`
}

// errorLevel and errorType describe a site: an exception's type is its class, the start of its message.
func errorLevel(e protocol.ErrorSite) string {
	if e.Kind == protocol.ErrorKindException {
		return LevelException
	}
	if t, ok := errorTypes[e.Type]; ok {
		return t.level
	}
	return LevelWarning
}

func errorType(e protocol.ErrorSite) string {
	if e.Kind == protocol.ErrorKindException {
		class, _, _ := strings.Cut(e.Message, ": ")
		return class
	}
	if t, ok := errorTypes[e.Type]; ok {
		return t.name
	}
	return "E_UNKNOWN"
}

// errorTotals sums a request's errors and exceptions; fatal tells an error that stopped it.
func (r *Request) errorTotals() (errors, exceptions uint64, fatal bool) {
	for _, e := range r.errorSites {
		switch {
		case e.Kind == protocol.ErrorKindException:
			exceptions += uint64(e.Count)
		case e.Kind == protocol.ErrorKindPHP:
			errors += uint64(e.Count)
			fatal = fatal || errorLevel(e) == LevelFatal
		default:
			errors += uint64(e.Count) // left out: mostly errors, which outnumber exceptions
		}
	}
	return errors, exceptions, fatal
}

// Errors gathers the errors and exceptions of the selected requests by place, the most serious first.
func (s *Store) Errors(sel Selector) ErrorReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	report := ErrorReport{Totals: []ErrorTotal{}, Groups: []ErrorGroup{}}
	type siteKey struct {
		kind uint8
		typ  uint16
		file string
		line uint32
	}
	groups := map[siteKey]*ErrorGroup{}
	totals := map[string]uint64{}
	for _, r := range s.selected(sel) {
		for _, e := range r.errorSites {
			if e.Kind == protocol.ErrorKindLeftOut {
				report.LeftOut += uint64(e.Count)
				continue
			}
			level := errorLevel(e)
			totals[level] += uint64(e.Count)
			key := siteKey{e.Kind, e.Type, e.File, e.Line}
			g := groups[key]
			if g == nil {
				stack := make([]string, len(e.Frames))
				for i, id := range e.Frames {
					stack[i] = r.frames[id]
				}
				kind := "error"
				if e.Kind == protocol.ErrorKindException {
					kind = "exception"
				}
				g = &ErrorGroup{Kind: kind, Level: level, Type: errorType(e), Message: e.Message, File: e.File,
					Line: e.Line, Stack: stack, Origin: originOf(stack, s.appNamespaces), RequestID: FormatID(r.ID)}
				groups[key] = g
			}
			// A request sends each site once: every site seen is one more request.
			g.Count += uint64(e.Count)
			g.Requests++
			g.MaxPerRequest = max(g.MaxPerRequest, e.Count)
		}
	}
	for _, g := range groups {
		report.Groups = append(report.Groups, *g)
	}
	sort.Slice(report.Groups, func(i, j int) bool {
		a, b := report.Groups[i], report.Groups[j]
		if levelRank[a.Level] != levelRank[b.Level] {
			return levelRank[a.Level] < levelRank[b.Level]
		}
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		if a.File != b.File {
			return a.File < b.File
		}
		return a.Line < b.Line
	})
	for level, n := range totals {
		report.Totals = append(report.Totals, ErrorTotal{Level: level, Count: n})
	}
	sort.Slice(report.Totals, func(i, j int) bool { return levelRank[report.Totals[i].Level] < levelRank[report.Totals[j].Level] })
	return report
}
