package profile

// Timeline is one request over time: its samples in order, each pointing to a stack, and its I/O events.
// The interface draws the stacks as a flame chart (time across, depth down) above the events.
type Timeline struct {
	RequestID  string `json:"request_id"`
	WallNs     uint64 `json:"wall_ns"` // measured, or the end of the last sample of a request not finished
	IntervalNs uint64 `json:"interval_ns"`
	// Stacks are the distinct call stacks, root first; Samples refer to them by index.
	Stacks    [][]string       `json:"stacks"`
	Samples   []TimelineSample `json:"samples"`
	Events    []IOEvent        `json:"events"`
	Truncated bool             `json:"truncated"`
}

// TimelineSample covers the time from OffsetNs - DurationNs to OffsetNs: a sample is taken at the end of the
// ticks it stands for.
type TimelineSample struct {
	OffsetNs   uint64 `json:"offset_ns"`
	DurationNs uint64 `json:"duration_ns"`
	Stack      int    `json:"stack"`
	Memory     uint64 `json:"memory,omitempty"` // in use at the sample
}

// Timeline returns the timeline of one request, or false when it is unknown.
func (s *Store) Timeline(id uint64, groupLibs bool) (Timeline, bool) {
	s.mu.Lock()
	r, ok := s.requests[id]
	if !ok {
		s.mu.Unlock()
		return Timeline{}, false
	}
	t := Timeline{RequestID: FormatID(id), WallNs: r.WallNs, IntervalNs: r.IntervalNs, Truncated: r.TimelineTruncated,
		Stacks: [][]string{}, Samples: []TimelineSample{}}
	index := map[*Stack]int{}
	for _, p := range r.timeline {
		i, known := index[p.Stack]
		if !known {
			frames := p.Stack.Frames
			if groupLibs {
				frames = s.groupedFrames(p.Stack)
			}
			i = len(t.Stacks)
			index[p.Stack] = i
			t.Stacks = append(t.Stacks, frames)
		}
		t.Samples = append(t.Samples, TimelineSample{OffsetNs: p.OffsetNs, DurationNs: uint64(p.Weight) * r.IntervalNs, Stack: i, Memory: p.Memory})
		if !r.Done {
			t.WallNs = max(t.WallNs, p.OffsetNs)
		}
	}
	s.mu.Unlock()
	t.Events = s.IO(Selector{IDs: []uint64{id}}).Events
	return t, true
}
