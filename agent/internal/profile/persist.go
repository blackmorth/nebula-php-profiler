package profile

import (
	"compress/gzip"
	"encoding/json"
	"log"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"time"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

// Profiles are kept on disk, one gzipped JSON file per finished request, so that they outlive a restart of the
// agent and a link to one stays valid. The directory mirrors the memory: a request evicted from memory or
// forgotten by Reset loses its file.

const savedSuffix = ".json.gz"

// savedRequest is the file format of a request. Fields are added, never renamed: older files must still load.
type savedRequest struct {
	ID            uint64                        `json:"id"`
	PID           uint32                        `json:"pid"`
	SAPI          string                        `json:"sapi"`
	Method        string                        `json:"method"`
	URI           string                        `json:"uri"`
	Start         time.Time                     `json:"start"`
	IntervalNs    uint64                        `json:"interval_ns"`
	Done          bool                          `json:"done"`
	WallNs        uint64                        `json:"wall_ns"`
	CPUNs         uint64                        `json:"cpu_ns"`
	PeakMemory    uint64                        `json:"peak_memory"`
	Status        uint16                        `json:"status"`
	Samples       uint64                        `json:"samples"`
	Dropped       uint64                        `json:"dropped"`
	FirstSeen     time.Time                     `json:"first_seen"`
	LastSeen      time.Time                     `json:"last_seen"`
	Stacks        []*Stack                      `json:"stacks"`
	Calls         map[string]*protocol.CallStat `json:"calls,omitempty"`
	Frames        map[uint32]string             `json:"frames,omitempty"`
	Facts         map[string]string             `json:"facts,omitempty"`
	Metrics       map[string]uint64             `json:"metrics,omitempty"`
	Events        []protocol.Event              `json:"events,omitempty"`
	ErrorSites    []protocol.ErrorSite          `json:"error_sites,omitempty"`
	EventsDropped uint64                        `json:"events_dropped,omitempty"`
	// Timeline: offset, weight and index in Stacks of each sample, in order.
	Timeline          [][3]uint64 `json:"timeline,omitempty"`
	TimelineTruncated bool        `json:"timeline_truncated,omitempty"`
	// TimelineMemory is the memory in use at each sample of Timeline; StartMemory and EndMemory at the first
	// and the last sample, which the timeline may not hold.
	TimelineMemory []uint64 `json:"timeline_memory,omitempty"`
	StartMemory    uint64   `json:"start_memory,omitempty"`
	EndMemory      uint64   `json:"end_memory,omitempty"`
	HighMemory     uint64   `json:"high_memory,omitempty"`
}

func toSaved(r *Request) *savedRequest {
	out := &savedRequest{
		ID: r.ID, PID: r.PID, SAPI: r.SAPI, Method: r.Method, URI: r.URI, Start: r.Start, IntervalNs: r.IntervalNs,
		Done: r.Done, WallNs: r.WallNs, CPUNs: r.CPUNs, PeakMemory: r.PeakMemory, Status: r.Status,
		Samples: r.Samples, Dropped: r.Dropped, FirstSeen: r.FirstSeen, LastSeen: r.LastSeen,
		Calls: make(map[string]*protocol.CallStat, len(r.calls)), Frames: make(map[uint32]string, len(r.frames)),
		Events: append([]protocol.Event(nil), r.events...), EventsDropped: r.EventsDropped,
		ErrorSites: append([]protocol.ErrorSite(nil), r.errorSites...),
	}
	index := make(map[*Stack]uint64, len(r.stacks))
	for _, st := range r.stacks {
		copied := *st
		index[st] = uint64(len(out.Stacks))
		out.Stacks = append(out.Stacks, &copied)
	}
	for _, p := range r.timeline {
		out.Timeline = append(out.Timeline, [3]uint64{p.OffsetNs, uint64(p.Weight), index[p.Stack]})
		out.TimelineMemory = append(out.TimelineMemory, p.Memory)
	}
	out.StartMemory, out.EndMemory, out.HighMemory = r.firstMemory, r.lastMemory, r.highMemory
	out.TimelineTruncated = r.TimelineTruncated
	for k, c := range r.calls {
		copied := *c
		out.Calls[k] = &copied
	}
	for k, v := range r.frames {
		out.Frames[k] = v
	}
	out.Metrics = maps.Clone(r.metrics)
	out.Facts = make(map[string]string, len(r.facts))
	for k, v := range r.facts {
		out.Facts[k] = v
	}
	return out
}

func fromSaved(s *savedRequest) *Request {
	r := &Request{
		ID: s.ID, PID: s.PID, SAPI: s.SAPI, Method: s.Method, URI: s.URI, Endpoint: EndpointOf(s.Method, s.URI),
		Start: s.Start, IntervalNs: s.IntervalNs, Done: s.Done, WallNs: s.WallNs, CPUNs: s.CPUNs,
		PeakMemory: s.PeakMemory, Status: s.Status, Samples: s.Samples, Dropped: s.Dropped,
		FirstSeen: s.FirstSeen, LastSeen: s.LastSeen, EventsDropped: s.EventsDropped,
		// A request saved before its end will never end: its process was gone.
		Superseded: !s.Done,
		stackIndex: make(map[uint64]*Stack, len(s.Stacks)), calls: s.Calls, frames: s.Frames, events: s.Events, errorSites: s.ErrorSites,
		saved: true, begun: true, inHistory: true, firstMemory: s.StartMemory, lastMemory: s.EndMemory, highMemory: s.HighMemory,
	}
	for _, st := range s.Stacks {
		r.addStack(st, framesHash(st.Frames))
		r.ticks += st.Ticks
	}
	for i, p := range s.Timeline {
		if p[2] < uint64(len(s.Stacks)) {
			point := TimelinePoint{OffsetNs: p[0], Weight: uint32(p[1]), Stack: s.Stacks[p[2]]}
			if i < len(s.TimelineMemory) {
				point.Memory = s.TimelineMemory[i]
			}
			r.timeline = append(r.timeline, point)
		}
	}
	r.TimelineTruncated = s.TimelineTruncated
	if r.calls == nil {
		r.calls = map[string]*protocol.CallStat{}
	}
	if r.frames == nil {
		r.frames = map[uint32]string{}
	}
	r.facts = s.Facts
	r.metrics = s.Metrics
	if r.facts == nil {
		r.facts = map[string]string{}
	}
	r.Site = siteOf(r.facts)
	return r
}

// Persist keeps the profiles in dir: it loads the ones saved there, then saves each request once it is over,
// every interval, until stop is closed.
func (s *Store) Persist(dir string, interval time.Duration, stop <-chan struct{}) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	loaded, err := s.load(dir)
	if err != nil {
		return err
	}
	if loaded > 0 {
		log.Printf("loaded %d saved profiles from %s", loaded, dir)
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				s.SaveFinished()
			}
		}
	}()
	return nil
}

func (s *Store) load(dir string) (int, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*"+savedSuffix))
	if err != nil {
		return 0, err
	}
	// Decompressing and decoding is the cost of starting the agent: the files are read on every CPU.
	loaded := make([]*Request, len(paths))
	next := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < runtime.GOMAXPROCS(0); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				r, err := readSaved(paths[i])
				if err != nil {
					log.Printf("skipping %s: %v", paths[i], err)
					continue
				}
				loaded[i] = r
			}
		}()
	}
	for i := range paths {
		next <- i
	}
	close(next)
	wg.Wait()
	var requests []*Request
	for _, r := range loaded {
		if r != nil {
			requests = append(requests, r)
		}
	}
	sort.Slice(requests, func(i, j int) bool { return requests[i].Start.Before(requests[j].Start) })

	s.mu.Lock()
	defer s.mu.Unlock()
	s.dir = dir
	for _, r := range requests {
		if _, exists := s.requests[r.ID]; exists {
			continue
		}
		for _, st := range r.stacks {
			s.intern(st.Frames)
		}
		s.requests[r.ID] = r
		s.order = append(s.order, r.ID)
	}
	s.evictOverCapacity()
	return len(s.requests), nil
}

func readSaved(path string) (*Request, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	var saved savedRequest
	if err := json.NewDecoder(gz).Decode(&saved); err != nil {
		return nil, err
	}
	return fromSaved(&saved), nil
}

// SaveFinished writes the requests that are over and not saved yet. Files are written outside the lock.
func (s *Store) SaveFinished() {
	s.mu.Lock()
	dir := s.dir
	now := s.now()
	var pending []*savedRequest
	for _, id := range s.order {
		r := s.requests[id]
		if !r.saved && r.State(now) != StateRunning {
			pending = append(pending, toSaved(r))
			r.saved = true
		}
	}
	s.mu.Unlock()
	for _, saved := range pending {
		if err := writeSaved(dir, saved); err != nil {
			log.Printf("cannot save profile %d: %v", saved.ID, err)
		}
	}
}

func savedPath(dir string, id uint64) string {
	return filepath.Join(dir, FormatID(id)+savedSuffix)
}

func writeSaved(dir string, saved *savedRequest) error {
	tmp, err := os.CreateTemp(dir, ".saving-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	gz := gzip.NewWriter(tmp)
	if err := json.NewEncoder(gz).Encode(saved); err != nil {
		tmp.Close()
		return err
	}
	if err := gz.Close(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), savedPath(dir, saved.ID))
}

// forgetFile removes the file of a request that left the store. Called with s.mu held.
func (s *Store) forgetFile(id uint64) {
	if s.dir == "" {
		return
	}
	if err := os.Remove(savedPath(s.dir, id)); err != nil && !os.IsNotExist(err) {
		log.Printf("cannot remove profile %d: %v", id, err)
	}
}
