package profile

import (
	"fmt"
	"math/bits"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

// Severity ranks a recommendation: what a developer in a hurry should fix first.
type Severity string

const (
	SeverityHigh   Severity = "high"
	SeverityMedium Severity = "medium"
	SeverityLow    Severity = "low"
)

var severityRank = map[Severity]int{SeverityHigh: 0, SeverityMedium: 1, SeverityLow: 2}

// Recommendation is one problem found in the selected requests, with what to do about it: the short list a
// developer in a hurry reads first. Rules use the samples, the I/O events and the settings the probe reports.
type Recommendation struct {
	ID       string   `json:"id"`
	Severity Severity `json:"severity"`
	Title    string   `json:"title"`
	Detail   string   `json:"detail"`
	Fix      string   `json:"fix"`
	// ImpactNs is the time per request the problem costs, as far as it can be measured; 0 when it cannot.
	ImpactNs uint64 `json:"impact_ns"`
	// Concerned says which part of the requests has the problem, when not all of them do: ImpactNs, spread over
	// every request, would hide what it costs where it happens.
	Concerned *Concerned `json:"concerned,omitempty"`
	// Related are the other problems with the same cause, the most serious first: fixing one fixes them all, or
	// most of them.
	Related []Recommendation `json:"related,omitempty"`
	// cause names the statement (see ioCause) the problem comes from; empty when it is not known to be one.
	cause string
}

// Concerned is the part of the selected requests a problem was seen in.
type Concerned struct {
	Requests int    `json:"requests"`
	Of       int    `json:"of"`
	ImpactNs uint64 `json:"impact_ns"` // per request concerned
}

// devEnvironments are APP_ENV values where checking files for changes is expected.
var devEnvironments = map[string]bool{"dev": true, "local": true, "test": true, "development": true}

// Recommendations lists the problems of the selected requests, the most serious first.
func (s *Store) Recommendations(sel Selector) []Recommendation {
	io := s.IO(sel)
	errs := s.Errors(sel)

	s.mu.Lock()
	defer s.mu.Unlock()
	requests := s.selected(sel)
	if len(requests) == 0 {
		return []Recommendation{}
	}
	f := newFindings(requests, io)
	f.errors = errs
	f.phpSettings()
	f.symfonyDebug()
	f.filesCheckedOnEveryPage()
	f.composerAutoload()
	f.frameworks()
	f.doctrineParameterTypes()
	f.failingCallsAndSlowQueries() // before the loops: as serious, a service that fails leads its loop
	f.ioLoops()
	f.fileAccess()
	f.waits()
	f.phpErrors()
	f.exceptionLoops()
	f.workerMemoryLeak()
	f.requestMemoryGrowth()

	out := f.found
	sort.SliceStable(out, func(i, j int) bool {
		if severityRank[out[i].Severity] != severityRank[out[j].Severity] {
			return severityRank[out[i].Severity] < severityRank[out[j].Severity]
		}
		return out[i].ImpactNs > out[j].ImpactNs
	})
	return gatherByCause(out)
}

// gatherByCause puts the problems that share a cause under the first of them: calls in a loop that all fail, and
// the exceptions they throw, read as one problem.
func gatherByCause(sorted []Recommendation) []Recommendation {
	out := make([]Recommendation, 0, len(sorted))
	first := map[string]int{} // cause → index in out
	for _, r := range sorted {
		if r.cause == "" {
			out = append(out, r)
			continue
		}
		if i, ok := first[r.cause]; ok {
			out[i].Related = append(out[i].Related, r)
			continue
		}
		first[r.cause] = len(out)
		out = append(out, r)
	}
	return out
}

// ioCause names a statement as the cause of problems.
func ioCause(kind, fingerprint string) string { return kind + " " + fingerprint }

var urlInMessage = regexp.MustCompile("https?://[^\\s\"'`<>]+")

// failedCallBehind finds the failing HTTP call an exception reports. HTTP clients (Guzzle and the AWS SDK on it,
// Symfony's) name the URL in the message. Empty when the exception is about something else.
func (f *findings) failedCallBehind(e ErrorGroup) string {
	url := urlInMessage.FindString(e.Message)
	if url == "" {
		return ""
	}
	fingerprint := Fingerprint(protocol.KindHTTP, url)
	for _, g := range f.io.Groups {
		if g.Kind == "http" && g.Failed > 0 && g.Fingerprint == fingerprint {
			return ioCause(g.Kind, g.Fingerprint)
		}
	}
	return ""
}

// findings is what the rules share: the selected requests, summed once, and the recommendations found so far.
type findings struct {
	requests   []*Request
	io         IOReport
	errors     ErrorReport
	sampledNs  uint64            // sampled wall time of all the requests: the base of every share
	facts      map[string]string // settings reported by the probe, the last request's winning
	env        string            // APP_ENV, lower case
	allCLI     bool              // only command-line scripts: OPcache does not matter
	fileEvents int
	// timeByKind is the sampled time of the stacks that contain a frame of each kind (once per stack), by bit.
	timeByKind [8]uint64
	found      []Recommendation
}

func newFindings(requests []*Request, io IOReport) *findings {
	f := &findings{requests: requests, io: io, facts: map[string]string{}, allCLI: true, found: []Recommendation{}}
	for _, r := range requests {
		f.sampledNs += r.SampledWallNs()
		for k, v := range r.facts {
			f.facts[k] = v
		}
		if r.SAPI != "cli" && r.SAPI != "phpdbg" {
			f.allCLI = false
		}
		f.fileEvents += r.countKind(protocol.KindFile)
		for _, st := range r.stacks {
			for kinds := st.frameKinds(); kinds != 0; kinds &= kinds - 1 {
				f.timeByKind[bits.TrailingZeros8(uint8(kinds))] += st.Ticks * r.IntervalNs
			}
		}
	}
	f.env = strings.ToLower(f.facts["APP_ENV"])
	return f
}

func (f *findings) add(r Recommendation) { f.found = append(f.found, r) }

func (f *findings) perRequest(ns uint64) uint64 { return ns / uint64(len(f.requests)) }

// share is the part of the sampled time ns stands for.
func (f *findings) share(ns uint64) float64 {
	if f.sampledNs == 0 {
		return 0
	}
	return float64(ns) / float64(f.sampledNs)
}

// timeIn is the sampled time of the stacks that contain a frame of kind, a single frameKind bit.
func (f *findings) timeIn(kind frameKind) uint64 {
	return f.timeByKind[bits.TrailingZeros8(uint8(kind))]
}

// addFor adds a problem seen in some of the requests only, totalNs being what it costs all of them together.
func (f *findings) addFor(requests int, totalNs uint64, r Recommendation) {
	r.ImpactNs = f.perRequest(totalNs)
	if requests > 0 && requests < len(f.requests) {
		r.Concerned = &Concerned{Requests: requests, Of: len(f.requests), ImpactNs: totalNs / uint64(requests)}
	}
	f.add(r)
}

// costs says how much of the time ns is, and how much per request: "12% of the time (3.4 ms per request)".
func (f *findings) costs(ns uint64) string {
	return pct(f.share(ns)) + " of the time (" + fmtMs(f.perRequest(ns)) + " per request)"
}

// pct writes a share as a whole percentage; a share that rounds to 0 but is there reads "under 1%".
func pct(v float64) string {
	if v > 0 && v < 0.005 {
		return "under 1%"
	}
	return strconv.FormatFloat(100*v, 'f', 0, 64) + "%"
}

func (f *findings) phpSettings() {
	facts := f.facts
	switch {
	case facts["opcache"] == "missing" && !f.allCLI:
		f.add(Recommendation{ID: "opcache-missing", Severity: SeverityHigh, Title: "OPcache is not installed",
			Detail: "PHP compiles every file again on every request. OPcache usually makes a framework application two to three times faster.",
			Fix:    "Install and enable OPcache (docker-php-ext-install opcache, or the php-opcache package)."})
	case facts["opcache"] == "off" && !f.allCLI:
		f.add(Recommendation{ID: "opcache-off", Severity: SeverityHigh, Title: "OPcache is disabled",
			Detail: "PHP compiles every file again on every request. OPcache usually makes a framework application two to three times faster.",
			Fix:    "opcache.enable=1"})
	case facts["opcache"] == "on" && facts["opcache.validate_timestamps"] == "1" && facts["opcache.revalidate_freq"] == "0" && !devEnvironments[f.env] && !f.allCLI:
		f.add(Recommendation{ID: "opcache-revalidate", Severity: SeverityLow, Title: "OPcache checks every file for changes on each request",
			Detail: "With opcache.validate_timestamps=1 and revalidate_freq=0, each included file costs a stat() call. Expected in development, wasted in production.",
			Fix:    "In production: opcache.validate_timestamps=0, and reload PHP-FPM when deploying (or revalidate_freq=60)."})
	}
	if strings.HasPrefix(facts["samples"], "off: opcache.jit") {
		f.add(Recommendation{ID: "jit-no-samples", Severity: SeverityHigh,
			Title:  "No call stacks: the JIT runs in mode opcache.jit=" + facts["opcache.jit"],
			Detail: "In every mode but tracing, PHP's JIT resumes the code wrongly after an engine interrupt (wrong results, endless warnings), and sampling raises one every interval: the probe takes no samples there. Queries, HTTP calls and counters are still recorded.",
			Fix:    "opcache.jit=tracing (the usual mode), or opcache.jit=disable while profiling."})
	}
	if mode, ok := facts["xdebug.mode"]; ok && mode != "off" {
		f.add(Recommendation{ID: "xdebug", Severity: SeverityHigh, Title: "Xdebug is loaded (mode " + mode + ")",
			Detail: "Xdebug slows every request, debugged or not, and distorts the profile: functions look slower than they are.",
			Fix:    "Remove the extension where you measure and in production, or set xdebug.mode=off."})
	}
}

// isDebugFrame: code that exists in Symfony's debug mode only.
func isDebugFrame(frame string) bool {
	return strings.Contains(frame, "\\Debug\\") || strings.Contains(frame, "\\DataCollector\\") ||
		strings.Contains(frame, "\\Stopwatch\\") || strings.Contains(frame, "Profiler\\Profiler::") ||
		strings.Contains(frame, "DebugClassLoader")
}

// symfonyDebug: the traceable services exist only in debug mode. Their inclusive time holds the real work they
// wrap (a traced dispatch runs the listeners), so the cost is the samples spent in debug code itself.
func (f *findings) symfonyDebug() {
	if f.timeIn(frameSymfonyDebug) == 0 {
		return
	}
	debug := leafTimeIn(f.requests, isDebugFrame)
	sev := SeverityMedium
	if f.share(debug) >= 0.10 {
		sev = SeverityHigh
	}
	detail := "Debug-only services (TraceableEventDispatcher and the like) wrap the application; their own work takes " +
		f.costs(debug) + ", and debug mode also checks the cache for changes."
	fix := "In production: APP_ENV=prod and APP_DEBUG=0. To measure a page, profile it with debug off too."
	if devEnvironments[f.env] {
		sev = SeverityLow
		fix = "Expected with APP_ENV=" + f.facts["APP_ENV"] + ": profile with APP_ENV=prod for timings close to production."
	}
	f.add(Recommendation{ID: "symfony-debug", Severity: sev, Title: "Symfony runs in debug mode", Detail: detail, Fix: fix, ImpactNs: f.perRequest(debug)})
}

// filesCheckedOnEveryPage: AssetMapper, the config cache.
func (f *findings) filesCheckedOnEveryPage() {
	assets, fresh := f.usual(frameAssetMapper), f.usual(frameConfigFresh)
	if assets.share >= 0.05 {
		f.add(Recommendation{ID: "asset-mapper", Severity: severityFor(assets.share, 0.25), Title: "AssetMapper checks the assets on every page",
			Detail:   "Building the import map and checking each asset file for changes takes " + assets.String() + ".",
			Fix:      "In production, run php bin/console asset-map:compile when deploying: assets are then served as files, without any check.",
			ImpactNs: assets.ns})
	} else if fresh.share >= 0.05 {
		f.add(Recommendation{ID: "config-fresh", Severity: severityFor(fresh.share, 0.25), Title: "Symfony checks its cache for changes on every request",
			Detail: "Checking the configuration files behind the cache takes " + pct(fresh.share) + " of the time; this happens in debug mode.",
			Fix:    "APP_DEBUG=0 in production.", ImpactNs: fresh.ns})
	}
}

// composerAutoload: Composer looking up class files on disk.
func (f *findings) composerAutoload() {
	if autoload := f.usual(frameAutoload); autoload.share >= 0.03 {
		f.add(Recommendation{ID: "composer-autoload", Severity: severityFor(autoload.share, 0.10), Title: "The Composer autoloader searches for class files",
			Detail: "Finding the file of each class on disk takes " + autoload.String() + ".",
			Fix:    "composer dump-autoload --optimize --classmap-authoritative when deploying (or --apcu).", ImpactNs: autoload.ns})
	}
}

// usualCost is what some work costs a request, as a time and as a share of it.
type usualCost struct {
	ns    uint64
	share float64
}

func (c usualCost) String() string {
	return pct(c.share) + " of the time (" + fmtMs(c.ns) + " per request)"
}

// usual is the cost of the code of a kind in the median request: the first one after a start compiles every file and
// loads every class, and alone it can weigh more than all the others together. The mean, when there are too few
// requests to tell.
func (f *findings) usual(kind frameKind) usualCost {
	if len(f.requests) < minRequestsForWarmup {
		total := f.timeIn(kind)
		return usualCost{ns: f.perRequest(total), share: f.share(total)}
	}
	spent, walls := make([]uint64, len(f.requests)), make([]uint64, len(f.requests))
	for i, r := range f.requests {
		walls[i] = r.SampledWallNs()
		for _, st := range r.stacks {
			if st.frameKinds()&kind != 0 {
				spent[i] += st.Ticks * r.IntervalNs
			}
		}
	}
	median := usualCost{ns: medianOf(spent)}
	if wall := medianOf(walls); wall > 0 {
		median.share = float64(median.ns) / float64(wall)
	}
	return median
}

// loopWhat and loopFix describe the I/O kinds whose loops (N+1) are reported.
var (
	loopWhat = map[string]string{"sql": "The same query", "cache": "The same cache call", "http": "The same HTTP call"}
	loopFix  = map[string]string{
		"sql":   "Load the rows in one query: a JOIN, WHERE id IN (...), or a Doctrine fetch join (addSelect) instead of lazy loading in the loop.",
		"cache": "Fetch the keys together: MGET, getMulti(), or one cache entry for the whole list.",
		"http":  "Call the service once for the whole list, cache the answers, or send the calls concurrently.",
	}
)

const (
	writeLoopFix = "Write the rows together: one INSERT with several VALUES, or one UPDATE or DELETE with WHERE id IN (...); " +
		"at least put the loop in one transaction, so that the database flushes to disk once instead of at every statement."
	slowWriteFix = "A write of a few rows mostly waits for the disk (one flush per transaction) or for a lock held by another one: " +
		"gather the writes of the request in one transaction, and keep transactions short. " +
		"An UPDATE or DELETE also needs an index on the columns of its WHERE."
)

// isWrite tells whether a query changes rows; the advice for reads (a JOIN, an index) does not apply to it.
func isWrite(query string) bool {
	verb, _, _ := strings.Cut(strings.TrimSpace(query), " ")
	switch strings.ToUpper(verb) {
	case "INSERT", "UPDATE", "DELETE", "REPLACE", "MERGE":
		return true
	}
	return false
}

// ioLoops: the same query, cache or HTTP call repeated from one place (N+1), the three costliest.
func (f *findings) ioLoops() {
	loops := 0
	for _, g := range f.io.Groups {
		if !g.Repeated || loops >= 3 || loopWhat[g.Kind] == "" {
			continue
		}
		loops++
		sev := SeverityMedium
		if g.MaxPerRequest >= 20 {
			sev = SeverityHigh
		}
		what, fix := loopWhat[g.Kind]+" is run", loopFix[g.Kind]
		if g.Kind == "sql" && isWrite(g.Fingerprint) {
			fix = writeLoopFix
		}
		if known, ok := storageCheckIn(g.loopStack); ok && g.Kind == "http" {
			what, fix = known.what, known.fix
		}
		f.addFor(g.Requests, f.loopCost(g), Recommendation{ID: "loop-" + g.Kind + "-" + strconv.Itoa(loops), Severity: sev,
			Title:  fmt.Sprintf("%s %d times in one request, from %s", what, g.MaxPerRequest, shortFrame(g.Origin)),
			Detail: g.Fingerprint, Fix: fix, cause: ioCause(g.Kind, g.Fingerprint)})
	}
}

func (f *findings) failingCallsAndSlowQueries() {
	for _, g := range f.io.Groups {
		if g.Kind == "http" && g.Count >= 2 && g.Failed == g.Count {
			f.add(f.failingCalls(g))
		}
		if g.Kind == "sql" && g.MaxNs >= 100_000_000 {
			fix := "Run EXPLAIN on it: an index on the columns of the WHERE and JOIN clauses is the usual fix."
			if isWrite(g.Fingerprint) {
				fix = slowWriteFix
			}
			f.addFor(g.Requests, g.TotalNs, Recommendation{ID: "slow-query", Severity: SeverityMedium, Title: "Slow query: " + fmtMs(g.MaxNs),
				Detail: g.Fingerprint, Fix: fix,
				cause: ioCause(g.Kind, g.Fingerprint)})
		}
	}
}

// failingCalls: an HTTP service none of whose calls succeeded. Only 404s is another matter than a broken service:
// storage clients (S3, Flysystem) ask whether a file exists that way, and a missing file is a valid answer.
func (f *findings) failingCalls(g IOGroup) Recommendation {
	roundTrips := "Each one still costs a round trip (" + fmtMs(f.perRequest(g.TotalNs)) + " per request)."
	if g.failures[404] == g.Count {
		return Recommendation{ID: "http-not-found", Severity: SeverityMedium,
			Title:    fmt.Sprintf("None of the %d HTTP calls to %s finds its file", g.Count, g.Fingerprint),
			Detail:   "Every answer is a 404. " + roundTrips,
			Fix:      "Expected while a cache fills (thumbnails made when a browser first shows them). If it lasts, the files are never stored: check that they are written where they are looked for, and remember which ones exist instead of asking on every page.",
			ImpactNs: f.perRequest(g.TotalNs), cause: ioCause(g.Kind, g.Fingerprint)}
	}
	return Recommendation{ID: "http-failing", Severity: SeverityHigh,
		Title:    fmt.Sprintf("All %d HTTP calls to %s fail", g.Count, g.Fingerprint),
		Detail:   "Answers: " + failedStatuses(g.failures) + ". " + roundTrips,
		Fix:      "Check the service, the URLs and the credentials.",
		ImpactNs: f.perRequest(g.TotalNs), cause: ioCause(g.Kind, g.Fingerprint)}
}

func (f *findings) fileAccess() {
	var reading uint64
	for _, t := range f.io.Totals {
		if t.Kind == "file" {
			reading = t.TotalNs
		}
	}
	// The count alone says little of a long run: 100 reads are nothing to a test suite of ten seconds.
	if per := f.fileEvents / len(f.requests); per >= 30 && f.share(reading) >= 0.01 {
		f.add(Recommendation{ID: "file-reads", Severity: SeverityLow, Title: fmt.Sprintf("%d file reads per request", per),
			Detail: "file_get_contents and file_put_contents calls; each one goes to the disk unless the result is cached.",
			Fix:    "Read the files once and keep the result (in a cache pool or OPcache-backed PHP arrays).", ImpactNs: f.perRequest(reading)})
	}
	stat := f.timeIn(frameFileCheck)
	if stat > 0 && f.share(stat) >= 0.05 {
		f.add(Recommendation{ID: "file-checks", Severity: severityFor(f.share(stat), 0.15), Title: "Many file system checks",
			Detail: "file_exists, is_file, filemtime and the like take " + f.costs(stat) + ".",
			Fix:    "Check once and remember the answer; raise realpath_cache_size if paths are resolved again and again.", ImpactNs: f.perRequest(stat)})
	}
}

// waits: sleeps and external commands.
func (f *findings) waits() {
	var slept, starting uint64
	commands := 0
	for _, t := range f.io.Totals {
		switch t.Kind {
		case "sleep":
			slept = t.TotalNs
		case "exec":
			starting, commands = t.TotalNs, t.Count
		}
	}
	// Symfony Process sleeps between two looks at its command: that is waiting for the command, not a pause.
	if inCommands := f.sleepsInCommands(); slept > inCommands {
		slept -= inCommands
	} else {
		slept = 0
	}
	if f.share(slept) >= 0.05 {
		f.addFor(f.requestsWith(protocol.KindSleep), slept, Recommendation{ID: "sleep", Severity: SeverityMedium, Title: "PHP sleeps " + pct(f.share(slept)) + " of the time",
			Detail: "sleep() and usleep() calls: the request waits without doing anything.", Fix: "Remove the waits from the request path, or move the work to a queue."})
	}
	// proc_open() returns as soon as the command is started: its end is waited for elsewhere, which only the samples show.
	if spent := starting + f.timeIn(frameCommandWait); commands > 0 && f.share(spent) >= 0.05 {
		f.addFor(f.requestsWith(protocol.KindExec), spent, Recommendation{ID: "exec", Severity: severityFor(f.share(spent), 0.5), Title: "External commands take " + pct(f.share(spent)) + " of the time",
			Detail: countPerRequest(uint64(commands), len(f.requests), "command", "commands") + " (proc_open, shell_exec, exec): PHP starts them and waits for their end." + f.commandOrigin(),
			Fix:    "Use a PHP library instead of the command, run several commands at the same time, or run them in a background job."})
	}
}

// requestsWith counts the requests that have events of a kind.
func (f *findings) requestsWith(kind uint8) int {
	n := 0
	for _, r := range f.requests {
		if r.countKind(kind) > 0 {
			n++
		}
	}
	return n
}

// commandOrigin names the code that runs the most commands, for the detail of a recommendation.
func (f *findings) commandOrigin() string {
	var most IOGroup
	for _, g := range f.io.Groups {
		if g.Kind == "exec" && g.Count > most.Count {
			most = g
		}
	}
	if most.Origin == "" {
		return ""
	}
	return " Most come from " + shortFrame(most.Origin) + "."
}

// sleepsInCommands is the sampled time of the sleeps made while waiting for an external command.
func (f *findings) sleepsInCommands() uint64 {
	var total uint64
	for _, r := range f.requests {
		for _, st := range r.stacks {
			if st.frameKinds()&frameCommandWait != 0 && st.Frames[len(st.Frames)-1] == "usleep" {
				total += st.Ticks * r.IntervalNs
			}
		}
	}
	return total
}

// phpErrors reports the errors the application raises: a fatal error first, then warnings and notices (bugs
// it ignores), then deprecations (code the next major version breaks), counted per request.
func (f *findings) phpErrors() {
	byLevel := map[string]uint64{}
	var fatal *ErrorGroup
	for i, g := range f.errors.Groups {
		byLevel[g.Level] += g.Count
		if g.Level == LevelFatal && fatal == nil {
			fatal = &f.errors.Groups[i]
		}
	}
	if fatal != nil {
		message, _, _ := strings.Cut(fatal.Message, "\n")
		f.add(Recommendation{ID: "fatal-error", Severity: SeverityHigh, Title: "Fatal error: " + message,
			Detail: fmt.Sprintf("%s:%d, in %d of %d requests.", fatal.File, fatal.Line, fatal.Requests, len(f.requests)),
			Fix:    "See the Errors view for its call stack."})
	}
	n := len(f.requests)
	if warnings := byLevel[LevelWarning] + byLevel[LevelNotice]; warnings > 0 {
		f.add(Recommendation{ID: "php-warnings", Severity: SeverityMedium,
			Title:  countPerRequest(warnings, n, "PHP warning or notice", "PHP warnings and notices"),
			Detail: "Each one is a bug PHP works around: an undefined variable or key, a wrong type, a failed call.",
			Fix:    "Fix them from the Errors view, which gives the line and the call stack of each."})
	}
	if deprecations := byLevel[LevelDeprecated]; deprecations > 0 {
		severity := SeverityLow
		if deprecations/uint64(n) >= 100 {
			severity = SeverityMedium
		}
		f.add(Recommendation{ID: "deprecations", Severity: severity,
			Title:  countPerRequest(deprecations, n, "deprecation", "deprecations"),
			Detail: "Code the next major version of PHP or of a library will refuse. Each one also runs the error handlers, which may log it or build a stack trace, even when error_reporting hides it.",
			Fix:    "Fix them from the Errors view, the most frequent first."})
	}
}

// exceptionCostNs is the order of magnitude of what throwing and catching an exception costs.
const exceptionCostNs = 50_000

// negligible: a few exceptions in a long run (a test suite, an import) are not a loop worth a look. Under a
// thousandth of the average request, unless they report failed calls, which cost much more than the exception.
func (f *findings) negligible(g ErrorGroup) bool {
	return uint64(g.MaxPerRequest)*exceptionCostNs < f.perRequest(f.sampledNs)/1000 && f.failedCallBehind(g) == ""
}

// exceptionLoops reports an exception thrown again and again from one place in a request: exceptions used as
// control flow, each one building a stack trace.
func (f *findings) exceptionLoops() {
	for _, g := range f.errors.Groups {
		if g.Kind == "exception" && g.MaxPerRequest >= RepeatedAt && !isUntypedDoctrineParameter(g) && !f.negligible(g) {
			f.add(Recommendation{ID: "exception-loop", Severity: SeverityMedium,
				Title:  fmt.Sprintf("%s thrown up to %d times in one request", g.Type, g.MaxPerRequest),
				Detail: fmt.Sprintf("%s:%d, from %s. Creating an exception collects the call stack.", g.File, g.Line, g.Origin),
				Fix:    "Check the condition before instead of catching the exception in a loop, or cache the answer.",
				cause:  f.failedCallBehind(g)})
		}
	}
}

// countPerRequest says how many there are in the requests: "3 deprecations" in one request, "1.5 deprecations per
// request", or "5 deprecations in 54 requests" when most requests have none.
func countPerRequest(count uint64, requests int, singular, plural string) string {
	word := plural
	if count == 1 {
		word = singular
	}
	per := float64(count) / float64(requests)
	switch {
	case requests == 1:
		return fmt.Sprintf("%d %s", count, word)
	case per < 1:
		return fmt.Sprintf("%d %s in %d requests", count, word, requests)
	case per < 10:
		average := strings.TrimSuffix(strconv.FormatFloat(per, 'f', 1, 64), ".0")
		if average == "1" {
			return "1 " + singular + " per request"
		}
		return average + " " + plural + " per request"
	}
	return strconv.FormatUint(uint64(per+0.5), 10) + " " + plural + " per request"
}

// plural writes a count and its noun: "1 request", "3 requests".
func plural(n int, singular, plural string) string {
	if n == 1 {
		return "1 " + singular
	}
	return strconv.Itoa(n) + " " + plural
}

// frameKind marks the frames some recommendations look for, one bit each.
type frameKind uint8

const (
	frameSymfonyDebug frameKind = 1 << iota // services that exist in debug mode only
	frameAssetMapper                        // building the import map, checking the assets
	frameConfigFresh                        // checking the files behind the config cache
	frameAutoload                           // Composer looking for a class file
	frameFileCheck                          // stat-like calls
	frameCommandWait                        // waiting for the end of an external command
)

func kindsOf(f string) frameKind {
	var k frameKind
	if strings.Contains(f, "\\Debug\\Traceable") || strings.Contains(f, "DebugClassLoader") {
		k |= frameSymfonyDebug
	}
	if strings.Contains(f, "AssetMapper") || strings.Contains(f, "ImportMap") || strings.Contains(f, "DirectoryResource::getMTimes") {
		k |= frameAssetMapper
	}
	if strings.HasPrefix(f, "Symfony\\Component\\Config\\Resource\\") && strings.HasSuffix(f, "::isFresh") {
		k |= frameConfigFresh
	}
	if strings.HasPrefix(f, "Composer\\Autoload\\ClassLoader::findFile") {
		k |= frameAutoload
	}
	switch f {
	case "file_exists", "is_file", "is_dir", "filemtime", "stat", "realpath", "is_readable", "glob", "scandir":
		k |= frameFileCheck
	case "proc_close", "Symfony\\Component\\Process\\Process::wait":
		k |= frameCommandWait
	}
	return k
}

// frameKinds are the kinds of all the frames of the stack, worked out once: its frames never change.
func (st *Stack) frameKinds() frameKind {
	if !st.kindsKnown {
		for _, f := range st.Frames {
			st.kinds |= kindsOf(f)
		}
		st.kindsKnown = true
	}
	return st.kinds
}

// leafTimeIn sums the sampled time of the stacks whose innermost frames match: the time spent in that code
// itself or in the PHP functions it called, not in the code it called back.
func leafTimeIn(requests []*Request, match func(frame string) bool) uint64 {
	var total uint64
	for _, r := range requests {
		for _, st := range r.stacks {
			for i := len(st.Frames) - 1; i >= 0; i-- {
				f := st.Frames[i]
				if match(f) {
					total += st.Ticks * r.IntervalNs
					break
				}
				if strings.Contains(f, "::") || strings.Contains(f, "\\") {
					break // user code that is not debug code: the work is the application's
				}
			}
		}
	}
	return total
}

func severityFor(share, high float64) Severity {
	if share >= high {
		return SeverityHigh
	}
	return SeverityMedium
}

// failedStatuses lists the answers of a group's failed calls, the most common first.
func failedStatuses(failures map[uint16]int) string {
	statuses := make([]uint16, 0, len(failures))
	for status := range failures {
		statuses = append(statuses, status)
	}
	sort.Slice(statuses, func(i, j int) bool {
		a, b := statuses[i], statuses[j]
		if failures[a] != failures[b] {
			return failures[a] > failures[b]
		}
		return a < b
	})
	parts := make([]string, len(statuses))
	for i, status := range statuses {
		label := strconv.Itoa(int(status))
		if status == 1 {
			label = "no response"
		}
		parts[i] = fmt.Sprintf("%s × %d", label, failures[status])
	}
	return strings.Join(parts, ", ")
}

// shortFrame drops the namespace: "PostController::list".
func shortFrame(frame string) string {
	cls, method, found := strings.Cut(frame, "::")
	if i := strings.LastIndexByte(cls, '\\'); i >= 0 {
		cls = cls[i+1:]
	}
	if found {
		return cls + "::" + method
	}
	return cls
}

func fmtMs(ns uint64) string {
	switch {
	case ns >= 1_000_000_000:
		return strconv.FormatFloat(float64(ns)/1e9, 'f', 2, 64) + " s"
	case ns >= 10_000_000:
		return strconv.FormatFloat(float64(ns)/1e6, 'f', 0, 64) + " ms"
	case ns >= 1_000_000:
		return strconv.FormatFloat(float64(ns)/1e6, 'f', 1, 64) + " ms"
	default:
		return strconv.FormatFloat(float64(ns)/1e3, 'f', 0, 64) + " µs"
	}
}
