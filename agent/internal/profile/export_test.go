package profile

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"testing"
)

func exportStore() *Store {
	s := NewStore(10)
	begin(s, 1, "GET", "/a")
	sample(s, 1, 2, 500, "{main}", "App\\A::run")
	sample(s, 1, 1, 600, "{main}", "App\\A::run", "PDOStatement::execute") // CPU counters are cumulative
	sample(s, 1, 1, 800, "{main}", "App\\A::run")
	end(s, 1, 4*ms)
	begin(s, 2, "GET", "/a")
	sample(s, 2, 3, 300, "{main}", "App\\A::run")
	end(s, 2, 3*ms)
	return s
}

func TestSpeedscopeKeepsEachRequestInOrder(t *testing.T) {
	var out bytes.Buffer
	if err := exportStore().WriteSpeedscope(&out, Selector{}); err != nil {
		t.Fatal(err)
	}
	var file speedscopeFile
	if err := json.Unmarshal(out.Bytes(), &file); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"weights":[`) || file.Schema == "" {
		t.Fatalf("not a speedscope file: %s", out.String())
	}
	if len(file.Profiles) != 2 {
		t.Fatalf("%d profiles, want one per request", len(file.Profiles))
	}
	p := file.Profiles[0]
	var order []string
	for i, sample := range p.Samples {
		var names []string
		for _, f := range sample {
			names = append(names, file.Shared.Frames[f].Name)
		}
		order = append(order, fmt.Sprintf("%s=%d", strings.Join(names, ";"), p.Weights[i]/ms))
	}
	want := "{main};App\\A::run=2 {main};App\\A::run;PDOStatement::execute=1 {main};App\\A::run=1"
	if got := strings.Join(order, " "); got != want {
		t.Errorf("samples of the first request:\n got %s\nwant %s", got, want)
	}
	if p.Unit != "nanoseconds" || p.EndValue != 4*ms {
		t.Errorf("unit %s, end %d: want nanoseconds and 4 ms", p.Unit, p.EndValue)
	}
	if len(file.Shared.Frames) != 3 {
		t.Errorf("%d frames, want each name once across the profiles", len(file.Shared.Frames))
	}
}

func TestPprofMergesTheRequests(t *testing.T) {
	var out bytes.Buffer
	if err := exportStore().WritePprof(&out, Selector{}); err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(&out)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	p := decodePprof(t, raw)
	if got, want := strings.Join(p.sampleTypes, " "), "wall/nanoseconds cpu/nanoseconds samples/count alloc_space/bytes"; got != want {
		t.Errorf("sample types %s, want %s", got, want)
	}
	if got, want := strings.Join(p.samples, " "), "{main};App\\A::run;PDOStatement::execute=[1000000 100 1 0] {main};App\\A::run=[6000000 1000 3 0]"; got != want {
		t.Errorf("samples:\n got %s\nwant %s", got, want)
	}
	if p.duration < 3*ms {
		t.Errorf("duration %d: the span of the requests, at least their longest", p.duration)
	}
	if p.period != ms || p.defaultType != "wall" {
		t.Errorf("period %d, default type %q: want 1 ms and wall", p.period, p.defaultType)
	}
}

// decodedPprof is what the test reads back of a profile: names resolved, stacks root first.
type decodedPprof struct {
	sampleTypes []string
	samples     []string
	period      uint64
	duration    uint64
	defaultType string
}

// decodePprof reads the fields WritePprof writes, with the field numbers of pprof's profile.proto.
func decodePprof(t *testing.T, raw []byte) decodedPprof {
	t.Helper()
	var strs []string
	var valueTypes, samples, locations, functions [][]byte
	var period, duration, defaultType uint64
	for field, value := range protoFields(t, raw) {
		switch field {
		case 1:
			valueTypes = append(valueTypes, value.bytes)
		case 2:
			samples = append(samples, value.bytes)
		case 4:
			locations = append(locations, value.bytes)
		case 5:
			functions = append(functions, value.bytes)
		case 6:
			strs = append(strs, string(value.bytes))
		case 10:
			duration = value.number
		case 12:
			period = value.number
		case 14:
			defaultType = value.number
		}
	}
	var p decodedPprof
	p.period, p.duration, p.defaultType = period, duration, strs[defaultType]
	for _, vt := range valueTypes {
		f := protoMessage(t, vt)
		p.sampleTypes = append(p.sampleTypes, strs[f[1][0].number]+"/"+strs[f[2][0].number])
	}
	functionName := map[uint64]string{}
	for _, fn := range functions {
		f := protoMessage(t, fn)
		functionName[f[1][0].number] = strs[f[2][0].number]
	}
	locationName := map[uint64]string{}
	for _, loc := range locations {
		f := protoMessage(t, loc)
		line := protoMessage(t, f[4][0].bytes)
		locationName[f[1][0].number] = functionName[line[1][0].number]
	}
	for _, s := range samples {
		f := protoMessage(t, s)
		ids, values := packedValues(t, f[1][0].bytes), packedValues(t, f[2][0].bytes)
		names := make([]string, len(ids))
		for i, id := range ids {
			names[len(ids)-1-i] = locationName[id]
		}
		p.samples = append(p.samples, fmt.Sprintf("%s=%v", strings.Join(names, ";"), values))
	}
	sort.Strings(p.samples)
	return p
}

type protoValue struct {
	number uint64
	bytes  []byte
}

func protoFields(t *testing.T, raw []byte) func(func(int, protoValue) bool) {
	return func(yield func(int, protoValue) bool) {
		for len(raw) > 0 {
			key := readVarint(t, &raw)
			var v protoValue
			switch key & 7 {
			case 0:
				v.number = readVarint(t, &raw)
			case 2:
				n := readVarint(t, &raw)
				v.bytes, raw = raw[:n], raw[n:]
			default:
				t.Fatalf("unexpected wire type %d", key&7)
			}
			if !yield(int(key>>3), v) {
				return
			}
		}
	}
}

func protoMessage(t *testing.T, raw []byte) map[int][]protoValue {
	fields := map[int][]protoValue{}
	for field, v := range protoFields(t, raw) {
		fields[field] = append(fields[field], v)
	}
	return fields
}

func packedValues(t *testing.T, raw []byte) []uint64 {
	var out []uint64
	for len(raw) > 0 {
		out = append(out, readVarint(t, &raw))
	}
	return out
}

func readVarint(t *testing.T, raw *[]byte) uint64 {
	var v uint64
	for shift := 0; ; shift += 7 {
		if len(*raw) == 0 {
			t.Fatal("truncated varint")
		}
		b := (*raw)[0]
		*raw = (*raw)[1:]
		v |= uint64(b&0x7f) << shift
		if b < 0x80 {
			return v
		}
	}
}
