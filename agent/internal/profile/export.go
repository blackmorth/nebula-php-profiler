// Exports to the formats other profilers read: speedscope's JSON and pprof's protocol buffer.
//
// speedscope: https://github.com/jlfwong/speedscope/wiki/Importing-from-custom-sources
// pprof: https://github.com/google/pprof/blob/main/proto/profile.proto, encoded here by hand so that the agent
// keeps no dependency.

package profile

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"time"
)

// speedscopeFile is the file format of https://www.speedscope.app/file-format-schema.json.
type speedscopeFile struct {
	Schema   string              `json:"$schema"`
	Name     string              `json:"name"`
	Exporter string              `json:"exporter"`
	Shared   speedscopeShared    `json:"shared"`
	Profiles []speedscopeProfile `json:"profiles"`
}

type speedscopeShared struct {
	Frames []speedscopeFrame `json:"frames"`
}

type speedscopeFrame struct {
	Name string `json:"name"`
}

type speedscopeProfile struct {
	Type       string   `json:"type"` // "sampled"
	Name       string   `json:"name"`
	Unit       string   `json:"unit"`
	StartValue uint64   `json:"startValue"`
	EndValue   uint64   `json:"endValue"`
	Samples    [][]int  `json:"samples"` // frame indexes, root first
	Weights    []uint64 `json:"weights"`
}

// WriteSpeedscope writes one speedscope profile per selected request, in wall nanoseconds. A request whose
// samples are all kept in order exports them in order, so that speedscope's "Time Order" view is its timeline;
// otherwise its distinct stacks follow one another.
func (s *Store) WriteSpeedscope(w io.Writer, sel Selector) error {
	s.mu.Lock()
	file := speedscopeFile{
		Schema:   "https://www.speedscope.app/file-format-schema.json",
		Name:     "Nebula PHP Profiler",
		Exporter: "nebula-agent",
		Shared:   speedscopeShared{Frames: []speedscopeFrame{}},
		Profiles: []speedscopeProfile{},
	}
	frameIndex := map[string]int{}
	indexes := func(frames []string) []int {
		out := make([]int, len(frames))
		for i, f := range frames {
			n, ok := frameIndex[f]
			if !ok {
				n = len(file.Shared.Frames)
				frameIndex[f] = n
				file.Shared.Frames = append(file.Shared.Frames, speedscopeFrame{Name: f})
			}
			out[i] = n
		}
		return out
	}
	for _, r := range s.selected(sel) {
		p := speedscopeProfile{Type: "sampled", Name: r.Endpoint + " #" + FormatID(r.ID), Unit: "nanoseconds",
			Samples: [][]int{}, Weights: []uint64{}}
		stackFrames := map[*Stack][]int{}
		add := func(st *Stack, weight uint64) {
			if weight == 0 {
				return
			}
			frames, ok := stackFrames[st]
			if !ok {
				frames = indexes(st.Frames)
				stackFrames[st] = frames
			}
			p.Samples = append(p.Samples, frames)
			p.Weights = append(p.Weights, weight)
			p.EndValue += weight
		}
		if len(r.timeline) > 0 && !r.TimelineTruncated {
			for _, point := range r.timeline {
				add(point.Stack, uint64(point.Weight)*r.IntervalNs)
			}
		} else {
			for _, st := range r.stacks {
				add(st, st.Ticks*r.IntervalNs)
			}
		}
		file.Profiles = append(file.Profiles, p)
	}
	s.mu.Unlock()
	return json.NewEncoder(w).Encode(file)
}

// pprof sample values, in the order of pprofSampleTypes.
const (
	pprofWall = iota
	pprofCPU
	pprofSamples
	pprofAlloc
	pprofValues
)

var pprofSampleTypes = [pprofValues][2]string{
	pprofWall:    {"wall", "nanoseconds"},
	pprofCPU:     {"cpu", "nanoseconds"},
	pprofSamples: {"samples", "count"},
	pprofAlloc:   {"alloc_space", "bytes"},
}

// WritePprof writes the selected requests merged into one gzipped pprof profile: wall and CPU time, samples
// and memory allocated per stack, for go tool pprof, Pyroscope, Grafana and the other tools that read it.
func (s *Store) WritePprof(w io.Writer, sel Selector) error {
	s.mu.Lock()
	var paths pathSums
	// The period is the sampling interval when the requests share one, 0 (unknown) when they do not. The duration
	// adds up the requests' wall times rather than spanning the first start to the last end: pprof shows the
	// samples as a share of the duration, and requests days apart would make that share meaningless.
	var intervalNs uint64
	mixedIntervals := false
	var start time.Time
	var durationNs uint64
	for i, r := range s.selected(sel) {
		if i == 0 {
			intervalNs = r.IntervalNs
		} else if r.IntervalNs != intervalNs {
			mixedIntervals = true
		}
		if start.IsZero() || r.Start.Before(start) {
			start = r.Start
		}
		durationNs += r.WallNs
		for _, st := range r.stacks {
			ids := s.frameIDs(st)
			paths.add(ids, st.idsHash, st.Ticks*r.IntervalNs, st.CPUNs, st.Samples, st.MemBytes)
		}
	}
	names := s.nameOf
	s.mu.Unlock()
	if mixedIntervals {
		intervalNs = 0
	}

	var b pprofBuilder
	b.str("") // index 0 is the empty string, by definition
	for _, t := range pprofSampleTypes {
		b.valueType(1, t[0], t[1])
	}
	functionOf := map[uint32]uint64{} // name number → function and location id
	var functions, locations protoBuffer
	for _, sum := range paths.paths {
		var sample protoBuffer
		leafFirst := make([]uint64, len(sum.ids))
		for i, id := range sum.ids {
			fn, ok := functionOf[id]
			if !ok {
				fn = uint64(len(functionOf) + 1)
				functionOf[id] = fn
				var f protoBuffer
				f.uint(1, fn)
				f.uint(2, uint64(b.str(names[id]))) // name
				functions.message(5, f)
				var line, loc protoBuffer
				line.uint(1, fn)
				loc.uint(1, fn)
				loc.message(4, line)
				locations.message(4, loc)
			}
			leafFirst[len(sum.ids)-1-i] = fn
		}
		sample.packed(1, leafFirst)
		sample.packed(2, []uint64{sum.wallNs, sum.cpuNs, sum.samples, sum.mem})
		b.out.message(2, sample)
	}
	b.out.raw(locations.bytes)
	b.out.raw(functions.bytes)
	wall, nanoseconds := b.str("wall"), b.str("nanoseconds") // already in the table, by the sample types
	for _, str := range b.strings {
		b.out.bytesField(6, []byte(str))
	}
	if !start.IsZero() {
		b.out.uint(9, uint64(start.UnixNano()))
	}
	b.out.uint(10, durationNs)
	var period protoBuffer
	period.uint(1, uint64(wall))
	period.uint(2, uint64(nanoseconds))
	b.out.message(11, period)
	b.out.uint(12, intervalNs)
	b.out.uint(14, uint64(wall)) // default_sample_type

	gz := gzip.NewWriter(w)
	if _, err := gz.Write(b.out.bytes); err != nil {
		return err
	}
	return gz.Close()
}

// pprofBuilder holds the profile message and its string table.
type pprofBuilder struct {
	out     protoBuffer
	strings []string
	index   map[string]int
}

func (b *pprofBuilder) str(s string) int {
	if b.index == nil {
		b.index = map[string]int{}
	}
	if i, ok := b.index[s]; ok {
		return i
	}
	b.index[s] = len(b.strings)
	b.strings = append(b.strings, s)
	return len(b.strings) - 1
}

func (b *pprofBuilder) valueType(field int, typ, unit string) {
	var v protoBuffer
	v.uint(1, uint64(b.str(typ)))
	v.uint(2, uint64(b.str(unit)))
	b.out.message(field, v)
}

// protoBuffer appends protocol buffer fields: varints (wire type 0) and length-delimited ones (wire type 2).
type protoBuffer struct {
	bytes []byte
}

func (p *protoBuffer) varint(v uint64) {
	for v >= 0x80 {
		p.bytes = append(p.bytes, byte(v)|0x80)
		v >>= 7
	}
	p.bytes = append(p.bytes, byte(v))
}

func (p *protoBuffer) uint(field int, v uint64) {
	p.varint(uint64(field) << 3)
	p.varint(v)
}

func (p *protoBuffer) bytesField(field int, data []byte) {
	p.varint(uint64(field)<<3 | 2)
	p.varint(uint64(len(data)))
	p.bytes = append(p.bytes, data...)
}

func (p *protoBuffer) message(field int, m protoBuffer) {
	p.bytesField(field, m.bytes)
}

func (p *protoBuffer) packed(field int, values []uint64) {
	var m protoBuffer
	for _, v := range values {
		m.varint(v)
	}
	p.bytesField(field, m.bytes)
}

func (p *protoBuffer) raw(data []byte) {
	p.bytes = append(p.bytes, data...)
}
