// The request list, per-request summaries, endpoint statistics and the agent's status.

package profile

import (
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

// Status summarises the store.
type Status struct {
	Requests  int     `json:"requests"`
	Samples   uint64  `json:"samples"`
	Dropped   uint64  `json:"dropped"`
	Malformed uint64  `json:"malformed"`
	Capacity  int     `json:"capacity"`
	UptimeSec float64 `json:"uptime_seconds"`
	// AppNamespaces lets the interface tell the application's code from its libraries.
	AppNamespaces []string `json:"app_namespaces"`
}

func (s *Store) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Status{Requests: len(s.requests), Malformed: s.malformed, Capacity: s.capacity,
		UptimeSec: time.Since(s.started).Seconds(), AppNamespaces: []string{}}
	for n := range s.appNamespaces {
		st.AppNamespaces = append(st.AppNamespaces, n)
	}
	sort.Strings(st.AppNamespaces)
	for _, r := range s.requests {
		st.Samples += r.Samples
		st.Dropped += r.Dropped
	}
	return st
}

// Summary describes a request in lists.
type Summary struct {
	ID       string `json:"id"`
	PID      uint32 `json:"pid"`
	SAPI     string `json:"sapi"`
	Method   string `json:"method"`
	URI      string `json:"uri"`
	Endpoint string `json:"endpoint"`
	// Site is the application the request is for, when the probe knows it: nebula.site, else the Host header.
	Site  string    `json:"site,omitempty"`
	Start time.Time `json:"start"`
	Done  bool      `json:"done"`
	State string    `json:"state"`
	// ElapsedNs is the measured wall time once done, otherwise the time from start to the last message.
	ElapsedNs     uint64 `json:"elapsed_ns"`
	Status        uint16 `json:"status"`
	WallNs        uint64 `json:"wall_ns"`
	CPUNs         uint64 `json:"cpu_ns"`
	SampledWallNs uint64 `json:"sampled_wall_ns"`
	PeakMemory    uint64 `json:"peak_memory"`
	// StartMemory and EndMemory are the memory in use at the first and the last sample.
	StartMemory uint64 `json:"start_memory,omitempty"`
	EndMemory   uint64 `json:"end_memory,omitempty"`
	Samples     uint64 `json:"samples"`
	Dropped     uint64 `json:"dropped"`
	Functions   int    `json:"functions_counted"`
	Queries     int    `json:"queries"`    // SQL events
	HTTPCalls   int    `json:"http_calls"` // HTTP events
	// Metrics are the application's own counters, nebula_count(); absent when it counted nothing.
	Metrics map[string]uint64 `json:"metrics,omitempty"`
	// Errors counts the PHP errors raised (warnings, deprecations...), Exceptions the throws; Fatal marks an
	// error that stopped the request.
	Errors     uint64 `json:"errors,omitempty"`
	Exceptions uint64 `json:"exceptions,omitempty"`
	Fatal      bool   `json:"fatal,omitempty"`
	// Parent is the profile of the PHP request that called this one with nebula_propagation_headers().
	Parent string `json:"parent,omitempty"`
}

func summarize(r *Request, now time.Time) Summary {
	elapsed := r.WallNs
	if !r.Done {
		elapsed = uint64(r.LastSeen.Sub(r.FirstSeen))
	}
	errors, exceptions, fatal := r.errorTotals()
	return Summary{
		Errors: errors, Exceptions: exceptions, Fatal: fatal, Parent: r.facts["parent"],
		ID: FormatID(r.ID), PID: r.PID, SAPI: r.SAPI, Method: r.Method, URI: r.URI, Endpoint: r.Endpoint, Site: r.Site,
		Start: r.Start, Done: r.Done, State: r.State(now), ElapsedNs: elapsed, Status: r.Status, WallNs: r.WallNs, CPUNs: r.CPUNs,
		SampledWallNs: r.SampledWallNs(), PeakMemory: r.PeakMemory, StartMemory: r.firstMemory, EndMemory: r.lastMemory, Samples: r.Samples, Dropped: r.Dropped,
		Functions: len(r.calls), Queries: r.countKind(protocol.KindSQL), HTTPCalls: r.countKind(protocol.KindHTTP),
		Metrics: maps.Clone(r.metrics), // encoded after the store's lock is released
	}
}

func (r *Request) countKind(kind uint8) int {
	n := 0
	for _, e := range r.events {
		if e.Kind == kind {
			n++
		}
	}
	return n
}

// Requests lists the newest requests first, those of the selected endpoint and site.
func (s *Store) Requests(sel Selector, limit int) []Summary {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Summary{}
	now := s.now()
	for i := len(s.order) - 1; i >= 0 && (limit <= 0 || len(out) < limit); i-- {
		r := s.requests[s.order[i]]
		if sel.matches(r) {
			out = append(out, summarize(r, now))
		}
	}
	return out
}

// Request returns one request summary.
func (s *Store) Request(id uint64) (Summary, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.requests[id]
	if !ok {
		return Summary{}, false
	}
	return summarize(r, s.now()), true
}

// EndpointStats aggregates the finished requests of an endpoint.
type EndpointStats struct {
	Endpoint   string `json:"endpoint"`
	Site       string `json:"site,omitempty"`
	Requests   int    `json:"requests"`
	AvgWallNs  uint64 `json:"avg_wall_ns"`
	P95WallNs  uint64 `json:"p95_wall_ns"`
	MaxWallNs  uint64 `json:"max_wall_ns"`
	AvgCPUNs   uint64 `json:"avg_cpu_ns"`
	PeakMemory uint64 `json:"peak_memory"`
	// Trend is the wall time of the latest requests, oldest first, at most trendLength of them.
	Trend []uint64 `json:"trend"`
	// ChangePct compares the median wall time of the newer half of the requests with the older half's: +40 is
	// 40% slower. 0 below minTrendRequests, too few to tell a change from noise.
	ChangePct int `json:"change_pct"`
}

const (
	trendLength      = 60
	minTrendRequests = 10
)

// wallChange is ChangePct for wall times in the order of the requests.
func wallChange(walls []uint64) int {
	if len(walls) < minTrendRequests {
		return 0
	}
	older, newer := medianOf(walls[:len(walls)/2]), medianOf(walls[len(walls)/2:])
	if older == 0 {
		return 0
	}
	return int(math.Round((float64(newer) - float64(older)) * 100 / float64(older)))
}

func medianOf(values []uint64) uint64 {
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	return sorted[len(sorted)/2]
}

// Endpoints ranks endpoints by total wall time, the best place to start optimising.
func (s *Store) Endpoints() []EndpointStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	walls := map[siteEndpoint][]uint64{} // in the order the requests came
	cpus := map[siteEndpoint]uint64{}
	peaks := map[siteEndpoint]uint64{}
	for _, id := range s.order {
		r := s.requests[id]
		if !r.Done {
			continue
		}
		ep := siteEndpoint{site: r.Site, endpoint: r.Endpoint}
		walls[ep] = append(walls[ep], r.WallNs)
		cpus[ep] += r.CPUNs
		peaks[ep] = max(peaks[ep], r.PeakMemory)
	}
	out := []EndpointStats{}
	for ep, inOrder := range walls {
		w := slices.Clone(inOrder)
		slices.Sort(w)
		var total uint64
		for _, v := range w {
			total += v
		}
		n := uint64(len(w))
		out = append(out, EndpointStats{
			Endpoint: ep.endpoint, Site: ep.site, Requests: len(w), AvgWallNs: total / n, P95WallNs: w[(len(w)*95-1)/100],
			MaxWallNs: w[len(w)-1], AvgCPUNs: cpus[ep] / n, PeakMemory: peaks[ep],
			Trend: inOrder[max(0, len(inOrder)-trendLength):], ChangePct: wallChange(inOrder),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		ti, tj := out[i].AvgWallNs*uint64(out[i].Requests), out[j].AvgWallNs*uint64(out[j].Requests)
		if ti != tj {
			return ti > tj
		}
		return out[i].Endpoint+out[i].Site < out[j].Endpoint+out[j].Site
	})
	return out
}

// FormatID writes a request id as a string: ids hold the pid in their high half and exceed the integers
// JavaScript represents exactly.
func FormatID(id uint64) string { return strconv.FormatUint(id, 10) }

// ParseID reads an id written by FormatID.
func ParseID(s string) (uint64, error) { return strconv.ParseUint(s, 10, 64) }
