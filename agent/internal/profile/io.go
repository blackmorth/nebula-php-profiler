package profile

import (
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

// Kind names of events, as the API reports them.
var kindNames = map[uint8]string{protocol.KindSQL: "sql", protocol.KindHTTP: "http", protocol.KindFile: "file",
	protocol.KindCache: "cache", protocol.KindQueue: "queue", protocol.KindExec: "exec", protocol.KindSleep: "sleep"}

// RepeatedAt is how many runs of the same statement from the same place, in one request, make a loop worth
// flagging: the N+1 pattern (one query per item of a list) or one HTTP call per image.
const RepeatedAt = 5

// IOTotal sums the events of one kind.
type IOTotal struct {
	Kind    string `json:"kind"`
	Count   int    `json:"count"`
	TotalNs uint64 `json:"total_ns"`
}

// IOGroup gathers the events that run the same statement: the same SQL with other values, the same URL
// pattern, the same file pattern.
type IOGroup struct {
	Kind        string `json:"kind"`
	Fingerprint string `json:"fingerprint"`
	Example     string `json:"example"` // one of the actual statements
	Count       int    `json:"count"`
	TotalNs     uint64 `json:"total_ns"`
	MaxNs       uint64 `json:"max_ns"`
	Failed      int    `json:"failed"`
	Requests    int    `json:"requests"` // requests that ran it
	// MaxPerRequest is the most runs in a single request; with Origin it tells a loop from a common query.
	MaxPerRequest int    `json:"max_per_request"`
	Origin        string `json:"origin"` // the application code that ran it most
	Repeated      bool   `json:"repeated"`
}

// IOEvent is one event, with the PHP code that made it.
type IOEvent struct {
	RequestID   string   `json:"request_id"`
	Kind        string   `json:"kind"`
	Label       string   `json:"label"`
	Fingerprint string   `json:"fingerprint"`
	OffsetNs    uint64   `json:"offset_ns"`
	DurationNs  uint64   `json:"duration_ns"`
	Status      uint16   `json:"status"`
	Origin      string   `json:"origin"`
	Stack       []string `json:"stack"` // innermost first
}

// IOReport is the I/O view of the selected requests.
type IOReport struct {
	Totals  []IOTotal `json:"totals"`
	Groups  []IOGroup `json:"groups"`
	Events  []IOEvent `json:"events"` // in order, for a single request only
	Dropped uint64    `json:"dropped"`
}

// IO gathers the queries, HTTP calls and file accesses of the selected requests.
func (s *Store) IO(sel Selector) IOReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	requests := s.selected(sel)
	report := IOReport{Totals: []IOTotal{}, Groups: []IOGroup{}, Events: []IOEvent{}}
	totals := map[string]*IOTotal{}
	groups := map[string]*IOGroup{}
	origins := map[string]map[string]int{} // group key -> origin -> runs
	for _, r := range requests {
		report.Dropped += r.EventsDropped
		perRequest := map[string]int{} // group key -> runs in this request
		perPlace := map[string]int{}   // group key + origin -> runs in this request
		for _, e := range r.events {
			kind := kindNames[e.Kind]
			if kind == "" {
				continue
			}
			stack := make([]string, len(e.Frames))
			for i, id := range e.Frames {
				stack[i] = r.frames[id]
			}
			origin := originOf(stack, s.appNamespaces)
			fp := Fingerprint(e.Kind, e.Label)
			key := kind + "\x00" + fp

			t := totals[kind]
			if t == nil {
				t = &IOTotal{Kind: kind}
				totals[kind] = t
			}
			t.Count++
			t.TotalNs += e.DurationNs

			g := groups[key]
			if g == nil {
				g = &IOGroup{Kind: kind, Fingerprint: fp, Example: e.Label}
				groups[key] = g
				origins[key] = map[string]int{}
			}
			g.Count++
			g.TotalNs += e.DurationNs
			g.MaxNs = max(g.MaxNs, e.DurationNs)
			if failed(e) {
				g.Failed++
			}
			if perRequest[key] == 0 {
				g.Requests++
			}
			perRequest[key]++
			g.MaxPerRequest = max(g.MaxPerRequest, perRequest[key])
			perPlace[key+"\x00"+origin]++
			if perPlace[key+"\x00"+origin] >= RepeatedAt {
				g.Repeated = true
			}
			origins[key][origin]++

			if len(requests) == 1 {
				report.Events = append(report.Events, IOEvent{
					RequestID: FormatID(r.ID), Kind: kind, Label: e.Label, Fingerprint: fp, OffsetNs: e.OffsetNs,
					DurationNs: e.DurationNs, Status: e.Status, Origin: origin, Stack: stack,
				})
			}
		}
	}
	for _, t := range totals {
		report.Totals = append(report.Totals, *t)
	}
	sort.Slice(report.Totals, func(i, j int) bool { return report.Totals[i].Kind > report.Totals[j].Kind })
	for key, g := range groups {
		best := 0
		for origin, n := range origins[key] {
			if n > best || (n == best && origin < g.Origin) {
				g.Origin, best = origin, n
			}
		}
		report.Groups = append(report.Groups, *g)
	}
	sort.Slice(report.Groups, func(i, j int) bool {
		a, b := report.Groups[i], report.Groups[j]
		if a.TotalNs != b.TotalNs {
			return a.TotalNs > b.TotalNs
		}
		return a.Fingerprint < b.Fingerprint
	})
	return report
}

// failed: status 1 is a failed call (an exception, false returned, no HTTP response), 400 and up an HTTP error.
func failed(e protocol.Event) bool {
	return e.Status == 1 || e.Status >= 400
}

// originOf names the code that made a call: the innermost frame of the application (its namespaces, its
// templates), else the innermost frame outside the libraries, else the innermost frame.
func originOf(stack []string, app map[string]bool) string {
	for _, f := range stack {
		if app[libraryOf(f)] || strings.Contains(f, ".twig") {
			return f
		}
	}
	for _, f := range stack {
		if libraryOf(f) == "" && !strings.HasPrefix(f, "{") && !strings.HasPrefix(f, "include ") {
			return f
		}
	}
	if len(stack) > 0 {
		return stack[0]
	}
	return ""
}

var (
	sqlString  = regexp.MustCompile(`'(?:[^'\\]|\\.|'')*'`)
	sqlNumber  = regexp.MustCompile(`\b\d+(?:\.\d+)?\b`)
	sqlList    = regexp.MustCompile(`\(\s*\?(?:\s*,\s*\?)+\s*\)`)
	sqlSpace   = regexp.MustCompile(`\s+`)
	keyNumber  = regexp.MustCompile(`\d+`)
	pathNumber = regexp.MustCompile(`\d`)
)

// Fingerprint reduces a statement to what stays the same between runs of the same code: SQL without its
// values, a URL or path without its identifiers. Events with the same fingerprint are grouped.
func Fingerprint(kind uint8, label string) string {
	switch kind {
	case protocol.KindSQL:
		fp := sqlString.ReplaceAllString(label, "?")
		fp = sqlNumber.ReplaceAllString(fp, "?")
		fp = sqlList.ReplaceAllString(fp, "(?)")
		return strings.TrimSpace(sqlSpace.ReplaceAllString(fp, " "))
	case protocol.KindHTTP:
		if u, err := url.Parse(label); err == nil && u.Host != "" {
			return u.Scheme + "://" + u.Host + genericPath(u.Path)
		}
		return genericPath(label)
	case protocol.KindCache, protocol.KindQueue, protocol.KindExec, protocol.KindSleep:
		// "GET user:42" and "GET user:43" are one statement; so are two sleeps of different lengths.
		return keyNumber.ReplaceAllString(label, "?")
	default:
		return genericPath(label)
	}
}

// genericPath replaces the segments of a path that name one thing among many (an id, a file name, a hash)
// by "*": /media/cache/thumb/uploads/photo-12.jpg becomes /media/cache/thumb/uploads/*.
func genericPath(path string) string {
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	segments := strings.Split(path, "/")
	for i, seg := range segments {
		if seg != "" && (pathNumber.MatchString(seg) || strings.Contains(seg, ".") || len(seg) > 24) {
			segments[i] = "*"
		}
	}
	return strings.Join(segments, "/")
}
