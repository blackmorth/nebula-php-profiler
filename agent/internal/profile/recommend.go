package profile

import (
	"fmt"
	"math/bits"
	"sort"
	"strconv"
	"strings"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

// Recommendation is one problem found in the selected requests, with what to do about it: the short list a
// developer in a hurry reads first. Rules use the samples, the I/O events and the settings the probe reports.
type Recommendation struct {
	ID       string `json:"id"`
	Severity string `json:"severity"` // high, medium or low
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Fix      string `json:"fix"`
	// ImpactNs is the time per request the problem costs, as far as it can be measured; 0 when it cannot.
	ImpactNs uint64 `json:"impact_ns"`
}

var severityRank = map[string]int{"high": 0, "medium": 1, "low": 2}

// devEnvironments are APP_ENV values where checking files for changes is expected.
var devEnvironments = map[string]bool{"dev": true, "local": true, "test": true, "development": true}

// Recommendations lists the problems of the selected requests, the most serious first.
func (s *Store) Recommendations(sel Selector) []Recommendation {
	io := s.IO(sel)

	s.mu.Lock()
	defer s.mu.Unlock()
	requests := s.selected(sel)
	out := []Recommendation{}
	if len(requests) == 0 {
		return out
	}
	n := uint64(len(requests))
	add := func(r Recommendation) { out = append(out, r) }

	var sampled uint64
	facts := map[string]string{}
	allCLI := true
	var fileEvents int
	for _, r := range requests {
		sampled += r.SampledWallNs()
		for k, v := range r.facts {
			facts[k] = v
		}
		if r.SAPI != "cli" && r.SAPI != "phpdbg" {
			allCLI = false
		}
		fileEvents += r.countKind(protocol.KindFile)
	}
	perRequest := func(ns uint64) uint64 { return ns / n }
	share := func(ns uint64) float64 {
		if sampled == 0 {
			return 0
		}
		return float64(ns) / float64(sampled)
	}
	// timeIn is the sampled time of the stacks that contain a frame of the given kind (once per stack), summed
	// for every kind in one pass over the stacks.
	var timeByKind [8]uint64
	for _, r := range requests {
		for _, st := range r.stacks {
			for kinds := st.frameKinds(); kinds != 0; kinds &= kinds - 1 {
				timeByKind[bits.TrailingZeros8(uint8(kinds))] += st.Ticks * r.IntervalNs
			}
		}
	}
	timeIn := func(kind frameKind) uint64 { return timeByKind[bits.TrailingZeros8(uint8(kind))] }
	pct := func(v float64) string { return strconv.FormatFloat(100*v, 'f', 0, 64) + "%" }
	ms := func(ns uint64) string { return fmtMs(ns) }
	env := strings.ToLower(facts["APP_ENV"])

	// PHP settings.
	switch {
	case facts["opcache"] == "missing" && !allCLI:
		add(Recommendation{ID: "opcache-missing", Severity: "high", Title: "OPcache is not installed",
			Detail: "PHP compiles every file again on every request. OPcache usually makes a framework application two to three times faster.",
			Fix:    "Install and enable OPcache (docker-php-ext-install opcache, or the php-opcache package)."})
	case facts["opcache"] == "off" && !allCLI:
		add(Recommendation{ID: "opcache-off", Severity: "high", Title: "OPcache is disabled",
			Detail: "PHP compiles every file again on every request. OPcache usually makes a framework application two to three times faster.",
			Fix:    "opcache.enable=1"})
	case facts["opcache"] == "on" && facts["opcache.validate_timestamps"] == "1" && facts["opcache.revalidate_freq"] == "0" && !devEnvironments[env] && !allCLI:
		add(Recommendation{ID: "opcache-revalidate", Severity: "low", Title: "OPcache checks every file for changes on each request",
			Detail: "With opcache.validate_timestamps=1 and revalidate_freq=0, each included file costs a stat() call. Expected in development, wasted in production.",
			Fix:    "In production: opcache.validate_timestamps=0, and reload PHP-FPM when deploying (or revalidate_freq=60)."})
	}
	if mode, ok := facts["xdebug.mode"]; ok && mode != "off" {
		add(Recommendation{ID: "xdebug", Severity: "high", Title: "Xdebug is loaded (mode " + mode + ")",
			Detail: "Xdebug slows every request, debugged or not, and distorts the profile: functions look slower than they are.",
			Fix:    "Remove the extension where you measure and in production, or set xdebug.mode=off."})
	}

	// Symfony in debug mode: the traceable services exist only there. Their inclusive time holds the real work
	// they wrap (a traced dispatch runs the listeners), so the cost is the samples spent in debug code itself.
	isDebugFrame := func(f string) bool {
		return strings.Contains(f, "\\Debug\\") || strings.Contains(f, "\\DataCollector\\") ||
			strings.Contains(f, "\\Stopwatch\\") || strings.Contains(f, "Profiler\\Profiler::") ||
			strings.Contains(f, "DebugClassLoader")
	}
	debugSeen := timeIn(frameSymfonyDebug)
	if debugSeen > 0 {
		debug := leafTimeIn(requests, isDebugFrame)
		sev := "medium"
		if share(debug) >= 0.10 {
			sev = "high"
		}
		detail := "Debug-only services (TraceableEventDispatcher and the like) wrap the application; their own work takes " +
			pct(share(debug)) + " of the time (" + ms(perRequest(debug)) + " per request), and debug mode also checks the cache for changes."
		fix := "In production: APP_ENV=prod and APP_DEBUG=0. To measure a page, profile it with debug off too."
		if devEnvironments[env] {
			sev = "low"
			fix = "Expected with APP_ENV=" + facts["APP_ENV"] + ": profile with APP_ENV=prod for timings close to production."
		}
		add(Recommendation{ID: "symfony-debug", Severity: sev, Title: "Symfony runs in debug mode", Detail: detail, Fix: fix, ImpactNs: perRequest(debug)})
	}

	// Files checked for changes on every page: AssetMapper, the config cache.
	assets := timeIn(frameAssetMapper)
	fresh := timeIn(frameConfigFresh)
	if assets > 0 && share(assets) >= 0.05 {
		add(Recommendation{ID: "asset-mapper", Severity: severityFor(share(assets), 0.25), Title: "AssetMapper checks the assets on every page",
			Detail:   "Building the import map and checking each asset file for changes takes " + pct(share(assets)) + " of the time (" + ms(perRequest(assets)) + " per request).",
			Fix:      "In production, run php bin/console asset-map:compile when deploying: assets are then served as files, without any check.",
			ImpactNs: perRequest(assets)})
	} else if fresh > 0 && share(fresh) >= 0.05 {
		add(Recommendation{ID: "config-fresh", Severity: severityFor(share(fresh), 0.25), Title: "Symfony checks its cache for changes on every request",
			Detail: "Checking the configuration files behind the cache takes " + pct(share(fresh)) + " of the time; this happens in debug mode.",
			Fix:    "APP_DEBUG=0 in production.", ImpactNs: perRequest(fresh)})
	}

	// Composer looking up class files.
	autoload := timeIn(frameAutoload)
	if autoload > 0 && share(autoload) >= 0.03 {
		add(Recommendation{ID: "composer-autoload", Severity: severityFor(share(autoload), 0.10), Title: "The Composer autoloader searches for class files",
			Detail: "Finding the file of each class on disk takes " + pct(share(autoload)) + " of the time (" + ms(perRequest(autoload)) + " per request).",
			Fix:    "composer dump-autoload --optimize --classmap-authoritative when deploying (or --apcu).", ImpactNs: perRequest(autoload)})
	}

	// I/O: loops, failing calls, slow queries, file accesses, sleeps, commands.
	loops := 0
	for _, g := range io.Groups {
		if !g.Repeated || loops >= 3 || (g.Kind != "sql" && g.Kind != "cache" && g.Kind != "http") {
			continue
		}
		loops++
		what := map[string]string{"sql": "The same query", "cache": "The same cache call", "http": "The same HTTP call"}[g.Kind]
		fix := map[string]string{
			"sql":   "Load the rows in one query: a JOIN, WHERE id IN (...), or a Doctrine fetch join (addSelect) instead of lazy loading in the loop.",
			"cache": "Fetch the keys together: MGET, getMulti(), or one cache entry for the whole list.",
			"http":  "Call the service once for the whole list, cache the answers, or send the calls concurrently.",
		}[g.Kind]
		sev := "medium"
		if g.MaxPerRequest >= 20 {
			sev = "high"
		}
		add(Recommendation{ID: "loop-" + g.Kind + "-" + strconv.Itoa(loops), Severity: sev,
			Title:  fmt.Sprintf("%s is run %d times in one request, from %s", what, g.MaxPerRequest, shortFrame(g.Origin)),
			Detail: g.Fingerprint, Fix: fix, ImpactNs: perRequest(g.TotalNs)})
	}
	for _, g := range io.Groups {
		if g.Kind == "http" && g.Count >= 2 && g.Failed == g.Count {
			statuses := failedStatuses(io.Events, g.Fingerprint)
			add(Recommendation{ID: "http-failing", Severity: "high",
				Title:    fmt.Sprintf("All %d HTTP calls to %s fail", g.Count, g.Fingerprint),
				Detail:   "Answers: " + statuses + ". Each one still costs a round trip (" + ms(perRequest(g.TotalNs)) + " per request).",
				Fix:      "Check the service and the URLs. A 404 on every call of a cache (thumbnails, generated files) means the files are never stored, so they are looked for and made again on every page.",
				ImpactNs: perRequest(g.TotalNs)})
		}
		if g.Kind == "sql" && g.MaxNs >= 100_000_000 {
			add(Recommendation{ID: "slow-query", Severity: "medium", Title: "Slow query: " + ms(g.MaxNs),
				Detail: g.Fingerprint, Fix: "Run EXPLAIN on it: an index on the columns of the WHERE and JOIN clauses is the usual fix.", ImpactNs: g.MaxNs})
		}
	}
	if per := fileEvents / len(requests); per >= 30 {
		add(Recommendation{ID: "file-reads", Severity: "low", Title: fmt.Sprintf("%d file reads per request", per),
			Detail: "file_get_contents and file_put_contents calls; each one goes to the disk unless the result is cached.",
			Fix:    "Read the files once and keep the result (in a cache pool or OPcache-backed PHP arrays)."})
	}
	stat := timeIn(frameFileCheck)
	if stat > 0 && share(stat) >= 0.05 {
		add(Recommendation{ID: "file-checks", Severity: severityFor(share(stat), 0.15), Title: "Many file system checks",
			Detail: "file_exists, is_file, filemtime and the like take " + pct(share(stat)) + " of the time (" + ms(perRequest(stat)) + " per request).",
			Fix:    "Check once and remember the answer; raise realpath_cache_size if paths are resolved again and again.", ImpactNs: perRequest(stat)})
	}
	for _, t := range io.Totals {
		if t.Kind == "sleep" && share(t.TotalNs) >= 0.05 {
			add(Recommendation{ID: "sleep", Severity: "medium", Title: "PHP sleeps " + ms(perRequest(t.TotalNs)) + " per request",
				Detail: "sleep() and usleep() calls: the request waits without doing anything.", Fix: "Remove the waits from the request path, or move the work to a queue.", ImpactNs: perRequest(t.TotalNs)})
		}
		if t.Kind == "exec" && share(t.TotalNs) >= 0.05 {
			add(Recommendation{ID: "exec", Severity: "medium", Title: fmt.Sprintf("%d external commands per request", t.Count/len(requests)),
				Detail: "Starting a process (proc_open, shell_exec, exec) takes " + ms(perRequest(t.TotalNs)) + " per request.",
				Fix:    "Use a PHP library instead of the command, or run it in a background job.", ImpactNs: perRequest(t.TotalNs)})
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		if severityRank[out[i].Severity] != severityRank[out[j].Severity] {
			return severityRank[out[i].Severity] < severityRank[out[j].Severity]
		}
		return out[i].ImpactNs > out[j].ImpactNs
	})
	return out
}

// frameKind marks the frames some recommendations look for, one bit each.
type frameKind uint8

const (
	frameSymfonyDebug frameKind = 1 << iota // services that exist in debug mode only
	frameAssetMapper                        // building the import map, checking the assets
	frameConfigFresh                        // checking the files behind the config cache
	frameAutoload                           // Composer looking for a class file
	frameFileCheck                          // stat-like calls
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

func severityFor(share, high float64) string {
	if share >= high {
		return "high"
	}
	return "medium"
}

func failedStatuses(events []IOEvent, fingerprint string) string {
	counts := map[string]int{}
	var order []string
	for _, e := range events {
		if e.Fingerprint != fingerprint {
			continue
		}
		label := strconv.Itoa(int(e.Status))
		if e.Status == 1 {
			label = "no response"
		}
		if counts[label] == 0 {
			order = append(order, label)
		}
		counts[label]++
	}
	if len(order) == 0 {
		return "errors"
	}
	parts := make([]string, len(order))
	for i, l := range order {
		parts[i] = fmt.Sprintf("%s × %d", l, counts[l])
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
