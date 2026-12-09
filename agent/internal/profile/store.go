// Package profile keeps the last profiled requests in memory and turns their samples into call trees,
// function tables and endpoint statistics.
package profile

import (
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

// frameSeparator joins frames into a map key; it cannot appear in a PHP function name.
const frameSeparator = "\x00"

// The probe sends a heartbeat every second while it profiles a request; past this silence its process is gone
// (killed, crashed) and the end message will never come.
const lostAfter = 3 * time.Second

// Request states, as the API reports them.
const (
	StateRunning     = "running"
	StateDone        = "done"
	StateInterrupted = "interrupted"
)

// Stack is one distinct call stack of a request and the time charged to it.
type Stack struct {
	Frames  []string
	Ticks   uint64 // timer ticks, see Request.IntervalNs
	CPUNs   uint64
	Samples uint64
}

// Request is one profiled PHP request (or CLI run).
type Request struct {
	ID         uint64
	PID        uint32
	SAPI       string
	Method     string
	URI        string
	Endpoint   string // method and path, the grouping key
	Start      time.Time
	IntervalNs uint64

	Done       bool
	WallNs     uint64
	CPUNs      uint64
	PeakMemory uint64
	Status     uint16
	Samples    uint64 // received
	Dropped    uint64 // lost between probe and agent, as reported by the probe

	FirstSeen time.Time // first message received, agent clock
	LastSeen  time.Time // last message received, agent clock
	// Superseded: the same process began another request, so this one will not end.
	Superseded bool

	stacks    map[string]*Stack
	calls     map[string]*protocol.CallStat
	lastCPUNs uint64
}

// SampledWallNs is the wall time covered by the received samples.
// State tells a finished request from one still running and from one whose process died.
func (r *Request) State(now time.Time) string {
	switch {
	case r.Done:
		return StateDone
	case r.Superseded || now.Sub(r.LastSeen) > lostAfter:
		return StateInterrupted
	default:
		return StateRunning
	}
}

func (r *Request) SampledWallNs() uint64 {
	var ticks uint64
	for _, s := range r.stacks {
		ticks += s.Ticks
	}
	return ticks * r.IntervalNs
}

// Store holds the most recent requests, oldest evicted first.
type Store struct {
	mu        sync.Mutex
	capacity  int
	requests  map[uint64]*Request
	order     []uint64
	malformed uint64
	started   time.Time
	now       func() time.Time // replaced in tests
	// appNamespaces are the first namespace segments of the application's own code, never folded.
	appNamespaces map[string]bool
}

// SetAppNamespaces names the application's root namespaces ("App" by default).
func (s *Store) SetAppNamespaces(names []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.appNamespaces = map[string]bool{}
	for _, n := range names {
		if n = strings.Trim(strings.TrimSpace(n), "\\"); n != "" {
			s.appNamespaces[n] = true
		}
	}
}

// NewStore keeps at most capacity requests.
func NewStore(capacity int) *Store {
	if capacity < 1 {
		capacity = 1
	}
	return &Store{capacity: capacity, requests: make(map[uint64]*Request), started: time.Now(), now: time.Now,
		appNamespaces: map[string]bool{"App": true}}
}

// EndpointOf groups requests by method and path, without the query string. Without a method the label is a
// script path or a name given to nebula_start(), kept whole.
func EndpointOf(method, uri string) string {
	if method == "" {
		return uri
	}
	path := uri
	if u, err := url.Parse(uri); err == nil && u.Path != "" {
		path = u.Path
	} else if i := strings.IndexByte(uri, '?'); i >= 0 {
		path = uri[:i]
	}
	return method + " " + path
}

// Apply records one decoded message.
func (s *Store) Apply(msg any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch m := msg.(type) {
	case *protocol.RequestBegin:
		r := s.request(m.RequestID)
		r.PID, r.SAPI, r.Method, r.URI = m.PID, m.SAPI, m.Method, m.URI
		r.Endpoint = EndpointOf(m.Method, m.URI)
		r.Start = time.Unix(0, int64(m.StartUnixNs))
		r.IntervalNs = m.IntervalNs
		for _, other := range s.requests {
			if other != r && other.PID == m.PID && !other.Done {
				other.Superseded = true
			}
		}
	case *protocol.Heartbeat:
		s.request(m.RequestID)
	case *protocol.Sample:
		r := s.request(m.RequestID)
		key := strings.Join(m.Frames, frameSeparator)
		st := r.stacks[key]
		if st == nil {
			st = &Stack{Frames: m.Frames}
			r.stacks[key] = st
		}
		st.Ticks += uint64(m.Weight)
		st.Samples++
		// CPU is cumulative per request: the delta since the previous sample belongs to this stack.
		if m.CPUNs > r.lastCPUNs {
			st.CPUNs += m.CPUNs - r.lastCPUNs
			r.lastCPUNs = m.CPUNs
		}
		r.Samples++
	case *protocol.RequestEnd:
		r := s.request(m.RequestID)
		r.Done = true
		r.WallNs, r.CPUNs, r.PeakMemory, r.Status = m.WallNs, m.CPUNs, m.PeakMemory, m.Status
		r.Dropped = uint64(m.Dropped)
	case *protocol.CallStats:
		r := s.request(m.RequestID)
		for _, e := range m.Entries {
			c := r.calls[e.Name]
			if c == nil {
				c = &protocol.CallStat{Name: e.Name}
				r.calls[e.Name] = c
			}
			c.Calls += e.Calls
			c.WallNs += e.WallNs
			c.SelfNs += e.SelfNs
			c.Memory += e.Memory
			c.MaxNs = max(c.MaxNs, e.MaxNs)
		}
	}
}

// Malformed counts a datagram that could not be decoded.
func (s *Store) Malformed() {
	s.mu.Lock()
	s.malformed++
	s.mu.Unlock()
}

func (s *Store) request(id uint64) *Request {
	now := s.now()
	if r, ok := s.requests[id]; ok {
		r.LastSeen = now
		return r
	}
	r := &Request{ID: id, IntervalNs: 1_000_000, Start: now, FirstSeen: now, LastSeen: now,
		stacks: make(map[string]*Stack), calls: make(map[string]*protocol.CallStat)}
	s.requests[id] = r
	s.order = append(s.order, id)
	for len(s.order) > s.capacity {
		delete(s.requests, s.order[0])
		s.order = s.order[1:]
	}
	return r
}

// Reset forgets every request.
func (s *Store) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = make(map[uint64]*Request)
	s.order = nil
}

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

// Selector chooses the requests a view aggregates: explicit ids, an endpoint, or all of them.
type Selector struct {
	IDs      []uint64
	Endpoint string
	// GroupLibraries folds the frames a library chains internally, in the call tree; see groupLibraries.
	GroupLibraries bool
}

func (s *Store) selected(sel Selector) []*Request {
	var out []*Request
	if len(sel.IDs) > 0 {
		for _, id := range sel.IDs {
			if r, ok := s.requests[id]; ok {
				out = append(out, r)
			}
		}
		return out
	}
	for _, id := range s.order {
		r := s.requests[id]
		if sel.Endpoint == "" || r.Endpoint == sel.Endpoint {
			out = append(out, r)
		}
	}
	return out
}

// Summary describes a request in lists.
type Summary struct {
	ID       string    `json:"id"`
	PID      uint32    `json:"pid"`
	SAPI     string    `json:"sapi"`
	Method   string    `json:"method"`
	URI      string    `json:"uri"`
	Endpoint string    `json:"endpoint"`
	Start    time.Time `json:"start"`
	Done     bool      `json:"done"`
	State    string    `json:"state"`
	// ElapsedNs is the measured wall time once done, otherwise the time from start to the last message.
	ElapsedNs     uint64 `json:"elapsed_ns"`
	Status        uint16 `json:"status"`
	WallNs        uint64 `json:"wall_ns"`
	CPUNs         uint64 `json:"cpu_ns"`
	SampledWallNs uint64 `json:"sampled_wall_ns"`
	PeakMemory    uint64 `json:"peak_memory"`
	Samples       uint64 `json:"samples"`
	Dropped       uint64 `json:"dropped"`
	Functions     int    `json:"functions_counted"`
}

func summarize(r *Request, now time.Time) Summary {
	elapsed := r.WallNs
	if !r.Done {
		elapsed = uint64(r.LastSeen.Sub(r.FirstSeen))
	}
	return Summary{
		ID: FormatID(r.ID), PID: r.PID, SAPI: r.SAPI, Method: r.Method, URI: r.URI, Endpoint: r.Endpoint,
		Start: r.Start, Done: r.Done, State: r.State(now), ElapsedNs: elapsed, Status: r.Status, WallNs: r.WallNs, CPUNs: r.CPUNs,
		SampledWallNs: r.SampledWallNs(), PeakMemory: r.PeakMemory, Samples: r.Samples, Dropped: r.Dropped,
		Functions: len(r.calls),
	}
}

// Requests lists the newest requests first, optionally for one endpoint.
func (s *Store) Requests(endpoint string, limit int) []Summary {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Summary{}
	now := s.now()
	for i := len(s.order) - 1; i >= 0 && (limit <= 0 || len(out) < limit); i-- {
		r := s.requests[s.order[i]]
		if endpoint == "" || r.Endpoint == endpoint {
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
	Requests   int    `json:"requests"`
	AvgWallNs  uint64 `json:"avg_wall_ns"`
	P95WallNs  uint64 `json:"p95_wall_ns"`
	MaxWallNs  uint64 `json:"max_wall_ns"`
	AvgCPUNs   uint64 `json:"avg_cpu_ns"`
	PeakMemory uint64 `json:"peak_memory"`
}

// Endpoints ranks endpoints by total wall time, the best place to start optimising.
func (s *Store) Endpoints() []EndpointStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	walls := map[string][]uint64{}
	cpus := map[string]uint64{}
	peaks := map[string]uint64{}
	for _, r := range s.requests {
		if !r.Done {
			continue
		}
		walls[r.Endpoint] = append(walls[r.Endpoint], r.WallNs)
		cpus[r.Endpoint] += r.CPUNs
		peaks[r.Endpoint] = max(peaks[r.Endpoint], r.PeakMemory)
	}
	out := []EndpointStats{}
	for ep, w := range walls {
		sort.Slice(w, func(i, j int) bool { return w[i] < w[j] })
		var total uint64
		for _, v := range w {
			total += v
		}
		n := uint64(len(w))
		out = append(out, EndpointStats{
			Endpoint: ep, Requests: len(w), AvgWallNs: total / n, P95WallNs: w[(len(w)*95-1)/100],
			MaxWallNs: w[len(w)-1], AvgCPUNs: cpus[ep] / n, PeakMemory: peaks[ep],
		})
	}
	sort.Slice(out, func(i, j int) bool {
		ti, tj := out[i].AvgWallNs*uint64(out[i].Requests), out[j].AvgWallNs*uint64(out[j].Requests)
		if ti != tj {
			return ti > tj
		}
		return out[i].Endpoint < out[j].Endpoint
	})
	return out
}
