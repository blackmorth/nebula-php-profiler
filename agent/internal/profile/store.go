// Package profile keeps the last profiled requests in memory and turns their samples into call trees,
// function tables and endpoint statistics.
package profile

import (
	"encoding/binary"
	"hash/maphash"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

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
	// MemBytes is the memory the request gained while this stack ran: the rise in memory usage since the previous
	// sample, when it rose. What a function frees is not subtracted: the graph says who allocates.
	MemBytes uint64

	kinds      frameKind // see frameKinds
	kindsKnown bool
	// grouped are the frames with the libraries folded, for the namespaces of Store.appVersion grouped is of.
	grouped      []string
	groupedOfApp uint64
	next         *Stack // in Request.stackIndex, the next stack of the same hash
	// ids number Frames in the store's name table of generation idsGen, see Store.frameIDs.
	ids     []uint32
	idsHash uint64 // see pathHash
	idsGen  uint64
	// groupedIDs number grouped, for the numbering groupedIDsGen and the namespaces groupedIDsOfApp.
	groupedIDs      []uint32
	groupedIDsHash  uint64
	groupedIDsGen   uint64
	groupedIDsOfApp uint64
}

// TimelinePoint is one sample in the order it was taken, for the timeline view.
type TimelinePoint struct {
	OffsetNs uint64 // since the start of the request
	Weight   uint32 // timer ticks it stands for
	Stack    *Stack
}

// maxTimelinePoints bounds the samples kept in order per request (20 s at the default interval); the
// aggregated stacks keep counting past it.
const maxTimelinePoints = 20000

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

	stacks []*Stack
	// stackIndex finds a stack by a hash of its frames as encoded by protocol.StackKey (colliding ones are chained
	// by Stack.next): keyed by the encoded frames themselves, the map held a second copy of every name.
	stackIndex map[uint64]*Stack
	ticks      uint64 // sum of the stacks' Ticks
	calls      map[string]*protocol.CallStat
	lastCPUNs  uint64
	// lastMemory is the memory usage at the previous sample; 0 before the first one.
	lastMemory uint64

	timeline []TimelinePoint
	// TimelineTruncated: samples past maxTimelinePoints are not in the timeline.
	TimelineTruncated bool

	facts  map[string]string // settings of the PHP that ran it, see protocol.Facts
	frames map[uint32]string // frame names the events refer to
	events []protocol.Event  // queries, HTTP calls and file accesses, in order
	// derived holds the fingerprint and origin of the first events, see derivedEvents.
	derived      []eventDerived
	derivedOfApp uint64
	derivedGen   uint64
	// EventsDropped counts the events the probe or the agent left out past their limit; they are still counted
	// in the call counts.
	EventsDropped uint64

	saved bool // written to the data directory, see Persist
	begun bool // its begin message arrived
}

// maxEvents bounds the events kept per request, as the probe does (MAX_EVENTS in probe/io.c).
const maxEvents = 10000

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
	return r.ticks * r.IntervalNs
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
	appVersion    uint64 // counts the changes of appNamespaces, see Stack.grouped
	// Frame names, one copy each, numbered: the views index arrays by these numbers rather than hash names.
	// namesGen counts the times the table started afresh, which renumbers the names (see Stack.ids).
	nameIDs  map[string]uint32
	nameOf   []string
	namesGen uint64
	dir      string // where profiles are saved, "" to keep them in memory only
}

// SetAppNamespaces names the application's root namespaces ("App" by default).
func (s *Store) SetAppNamespaces(names []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.appNamespaces = map[string]bool{}
	s.appVersion++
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
		appNamespaces: map[string]bool{"App": true}, appVersion: 1, nameIDs: map[string]uint32{}, namesGen: 1}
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
		// The id of a request already begun: a restarted PHP reused it. The old profile gives way.
		if old, ok := s.requests[m.RequestID]; ok && old.begun {
			s.forget(m.RequestID)
		}
		r := s.request(m.RequestID)
		r.begun = true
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
		raw := m.RawFrames
		if raw == nil {
			raw = []byte(protocol.StackKey(m.Frames))
		}
		hash := maphash.Bytes(stackSeed, raw)
		st := r.stackIndex[hash]
		for st != nil && !st.sameFrames(raw) {
			st = st.next
		}
		if st == nil {
			st = &Stack{Frames: s.intern(m.FrameNames())}
			r.addStack(st, hash)
		}
		st.Ticks += uint64(m.Weight)
		r.ticks += uint64(m.Weight)
		st.Samples++
		// CPU is cumulative per request: the delta since the previous sample belongs to this stack.
		if m.CPUNs > r.lastCPUNs {
			st.CPUNs += m.CPUNs - r.lastCPUNs
			r.lastCPUNs = m.CPUNs
		}
		if r.lastMemory > 0 && m.Memory > r.lastMemory {
			st.MemBytes += m.Memory - r.lastMemory
		}
		if m.Memory > 0 {
			r.lastMemory = m.Memory
		}
		if len(r.timeline) < maxTimelinePoints {
			r.timeline = append(r.timeline, TimelinePoint{OffsetNs: m.OffsetNs, Weight: m.Weight, Stack: st})
		} else {
			r.TimelineTruncated = true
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
	case *protocol.Facts:
		r := s.request(m.RequestID)
		for _, f := range m.Entries {
			r.facts[f.Key] = f.Value
		}
	case *protocol.Frames:
		r := s.request(m.RequestID)
		for _, f := range m.Entries {
			r.frames[f.ID] = f.Name
		}
	case *protocol.Events:
		r := s.request(m.RequestID)
		for _, e := range m.Entries {
			switch {
			case e.Kind == protocol.KindDropped:
				r.EventsDropped += e.DurationNs
			case len(r.events) >= maxEvents:
				r.EventsDropped++
			default:
				r.events = append(r.events, e)
			}
		}
	}
}

// Malformed counts a datagram that could not be decoded.
func (s *Store) Malformed() {
	s.mu.Lock()
	s.malformed++
	s.mu.Unlock()
}

const maxInternedNames = 1 << 20

// stackSeed seeds the hashes of Request.stackIndex.
var stackSeed = maphash.MakeSeed()

// framesHash is maphash.Bytes(stackSeed, raw) for the frames encoded as protocol.StackKey does, without the
// encoded copy: maphash hashes a stream as it hashes its concatenation.
func framesHash(frames []string) uint64 {
	var h maphash.Hash
	h.SetSeed(stackSeed)
	for _, f := range frames {
		h.WriteByte(byte(len(f)))
		h.WriteByte(byte(len(f) >> 8))
		h.WriteString(f)
	}
	return h.Sum64()
}

// addStack records a new stack of the request; hash is that of its encoded frames.
func (r *Request) addStack(st *Stack, hash uint64) {
	st.next = r.stackIndex[hash]
	r.stackIndex[hash] = st
	r.stacks = append(r.stacks, st)
}

// sameFrames tells whether raw, frames encoded as protocol.StackKey does, are the frames of the stack.
func (st *Stack) sameFrames(raw []byte) bool {
	for _, f := range st.Frames {
		if len(raw) < 2+len(f) {
			return false
		}
		n := int(binary.LittleEndian.Uint16(raw))
		if n != len(f) || string(raw[2:2+n]) != f {
			return false
		}
		raw = raw[2+n:]
	}
	return len(raw) == 0
}

// intern makes the frames of a new stack share the names already held by the store's other stacks: one copy
// of each name, and merging the stacks of many requests compares names that are mostly the same string, which
// Go tells equal from their address alone.
func (s *Store) intern(frames []string) []string {
	// Names of evicted requests stay; past this many (generated code, eval), start afresh.
	if len(s.nameOf) > maxInternedNames {
		s.resetNames()
	}
	for i, f := range frames {
		frames[i] = s.nameOf[s.nameID(f)]
	}
	return frames
}

func (s *Store) resetNames() {
	s.nameIDs = map[string]uint32{}
	s.nameOf = nil
	s.namesGen++
}

// nameID numbers a name, adding it to the table if new.
func (s *Store) nameID(name string) uint32 {
	if id, ok := s.nameIDs[name]; ok {
		return id
	}
	id := uint32(len(s.nameOf))
	s.nameIDs[name] = id
	s.nameOf = append(s.nameOf, name)
	return id
}

// frameIDs are the numbers of the stack's frames, worked out once per numbering.
func (s *Store) frameIDs(st *Stack) []uint32 {
	if st.idsGen != s.namesGen {
		st.ids = st.ids[:0]
		for _, f := range st.Frames {
			st.ids = append(st.ids, s.nameID(f))
		}
		st.idsHash = pathHash(st.ids)
		st.idsGen = s.namesGen
	}
	return st.ids
}

func (s *Store) request(id uint64) *Request {
	now := s.now()
	if r, ok := s.requests[id]; ok {
		r.LastSeen = now
		r.saved = false // saved before this message (taken for interrupted, say): save it again
		return r
	}
	r := &Request{ID: id, IntervalNs: 1_000_000, Start: now, FirstSeen: now, LastSeen: now,
		stackIndex: make(map[uint64]*Stack), calls: make(map[string]*protocol.CallStat),
		frames: make(map[uint32]string), facts: make(map[string]string)}
	s.requests[id] = r
	s.order = append(s.order, id)
	s.evictOverCapacity()
	return r
}

// forget drops one request and its file.
func (s *Store) forget(id uint64) {
	delete(s.requests, id)
	s.forgetFile(id)
	for i, other := range s.order {
		if other == id {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
}

func (s *Store) evictOverCapacity() {
	for len(s.order) > s.capacity {
		delete(s.requests, s.order[0])
		s.forgetFile(s.order[0])
		s.order = s.order[1:]
	}
}

// Reset forgets every request.
func (s *Store) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range s.order {
		s.forgetFile(id)
	}
	s.requests = make(map[uint64]*Request)
	s.order = nil
	s.resetNames()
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
	Queries       int    `json:"queries"`    // SQL events
	HTTPCalls     int    `json:"http_calls"` // HTTP events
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
		Functions: len(r.calls), Queries: r.countKind(protocol.KindSQL), HTTPCalls: r.countKind(protocol.KindHTTP),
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
