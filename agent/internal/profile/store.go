// Package profile keeps the last profiled requests in memory and turns their samples into call trees,
// function tables and endpoint statistics.
package profile

import (
	"hash/maphash"
	"net/url"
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
	Endpoint   string // method and path, the grouping key within Site
	Site       string // see siteOf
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
	// firstMemory and lastMemory are the memory usage at the first and the latest sample; 0 before the first one.
	// The first is what the request started with: in a worker, what the requests before it left.
	firstMemory, lastMemory uint64
	// highMemory is the highest memory usage of the samples: a request often frees what it built before its end.
	highMemory uint64

	timeline []TimelinePoint
	// TimelineTruncated: samples past maxTimelinePoints are not in the timeline.
	TimelineTruncated bool

	facts map[string]string // settings of the PHP that ran it, see protocol.Facts
	// metrics are the application's counters, nebula_count(); nil when it counted nothing.
	metrics map[string]uint64
	frames  map[uint32]string // frame names the events refer to
	events  []protocol.Event  // queries, HTTP calls and file accesses, in order
	// errorSites are where PHP raised errors or threw exceptions, with how many times; the probe's left-out
	// count comes as a site of kind ErrorKindLeftOut.
	errorSites []protocol.ErrorSite
	// derived holds the fingerprint and origin of the first events, see derivedEvents.
	derived      []eventDerived
	derivedOfApp uint64
	derivedGen   uint64
	// EventsDropped counts the events the probe or the agent left out past their limit; they are still counted
	// in the call counts.
	EventsDropped uint64

	saved bool // written to the data directory, see Persist
	// inHistory: counted in the history, see RecordHistory; a request loaded from disk was before it was saved.
	inHistory bool
	begun     bool // its begin message arrived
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
		s.applyBegin(m)
	case *protocol.Heartbeat:
		s.request(m.RequestID)
	case *protocol.Sample:
		s.applySample(m)
	case *protocol.RequestEnd:
		s.applyEnd(m)
	case *protocol.CallStats:
		s.applyCallStats(m)
	case *protocol.Facts:
		s.applyFacts(m)
	case *protocol.Metrics:
		s.applyMetrics(m)
	case *protocol.Frames:
		s.applyFrames(m)
	case *protocol.Events:
		s.applyEvents(m)
	case *protocol.Errors:
		s.applyErrors(m)
	}
}

// applyBegin opens a request. The id of a request already begun means a restarted PHP reused it: the old
// profile gives way. Other unfinished requests of the same process will never end.
func (s *Store) applyBegin(m *protocol.RequestBegin) {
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
}

// applySample charges a sample to its stack, found by a hash of the frames as they came in the datagram.
func (s *Store) applySample(m *protocol.Sample) {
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
		if r.firstMemory == 0 {
			r.firstMemory = m.Memory
		}
		r.lastMemory = m.Memory
		r.highMemory = max(r.highMemory, m.Memory)
	}
	if len(r.timeline) < maxTimelinePoints {
		r.timeline = append(r.timeline, TimelinePoint{OffsetNs: m.OffsetNs, Weight: m.Weight, Stack: st, Memory: m.Memory})
	} else {
		r.TimelineTruncated = true
	}
	r.Samples++
}

// applyEnd closes a request with its totals.
func (s *Store) applyEnd(m *protocol.RequestEnd) {
	r := s.request(m.RequestID)
	r.Done = true
	r.WallNs, r.CPUNs, r.PeakMemory, r.Status = m.WallNs, m.CPUNs, m.PeakMemory, m.Status
	r.Dropped = uint64(m.Dropped)
}

// applyCallStats adds the observer's counts; the probe spreads them over as many datagrams as they need.
func (s *Store) applyCallStats(m *protocol.CallStats) {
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

// applyFacts records the settings the recommendations need (type 8 messages).
func (s *Store) applyFacts(m *protocol.Facts) {
	r := s.request(m.RequestID)
	for _, f := range m.Entries {
		r.facts[f.Key] = f.Value
	}
	r.Site = siteOf(r.facts)
}

// applyMetrics records the application's counters (type 9 messages), the totals of the request.
func (s *Store) applyMetrics(m *protocol.Metrics) {
	r := s.request(m.RequestID)
	if r.metrics == nil {
		r.metrics = make(map[string]uint64, len(m.Entries))
	}
	for _, e := range m.Entries {
		r.metrics[e.Name] = e.Value
	}
}

// maxErrorSites bounds what a request keeps, whatever a datagram claims: the probe sends at most 100 sites.
const maxErrorSites = 200

// applyErrors records the error sites of a request (type 10 messages, sent at its end).
func (s *Store) applyErrors(m *protocol.Errors) {
	r := s.request(m.RequestID)
	room := maxErrorSites - len(r.errorSites)
	r.errorSites = append(r.errorSites, m.Entries[:min(len(m.Entries), max(room, 0))]...)
}

// applyFrames names the frame ids the events refer to.
func (s *Store) applyFrames(m *protocol.Frames) {
	r := s.request(m.RequestID)
	for _, f := range m.Entries {
		r.frames[f.ID] = f.Name
	}
}

// applyEvents keeps the I/O events, up to maxEvents; the probe reports the ones it dropped as a count.
func (s *Store) applyEvents(m *protocol.Events) {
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

// Selector chooses the requests a view aggregates: explicit ids, an endpoint, or all of them.
type Selector struct {
	IDs      []uint64
	Endpoint string
	Site     string
	// GroupLibraries folds the frames a library chains internally, in the call tree; see groupLibraries.
	GroupLibraries bool
}

// matches tells whether a request is of the endpoint and site selected, when they are.
func (sel Selector) matches(r *Request) bool {
	return (sel.Endpoint == "" || r.Endpoint == sel.Endpoint) && (sel.Site == "" || r.Site == sel.Site)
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
		if sel.matches(r) {
			out = append(out, r)
		}
	}
	return out
}
