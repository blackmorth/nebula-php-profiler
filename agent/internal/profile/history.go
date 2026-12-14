// The history keeps, for weeks, what the profiled requests measured, hour by hour and endpoint by endpoint: the
// store forgets a request past its capacity, the trends of production need far longer. A request costs a few
// counters in its hour, whatever its size, so the history of a sampled production stays small.

package profile

import (
	"cmp"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// wallBuckets split wall times on a log scale, six buckets per doubling from 100 µs (bucket 0 holds anything
// faster) to nearly four minutes. A percentile is interpolated within its bucket, so that a steady endpoint reads
// steady from one period to the next instead of jumping a bucket.
const (
	wallBuckets     = 128
	wallBucketBase  = 100e3 // ns
	bucketsPerOctet = 6
)

// Bounds that keep a history of a busy site, or of one whose paths are not grouped, in memory.
const (
	maxHistoryEndpoints = 300 // per hour; the others count under otherEndpoints
	keptDayFunctions    = 100 // functions per endpoint and day, by self time
	otherEndpoints      = "(other endpoints)"
)

// HourStats adds up the requests of one endpoint in one hour.
type HourStats struct {
	Requests   uint64              `json:"requests"`
	WallNs     uint64              `json:"wall_ns"`
	CPUNs      uint64              `json:"cpu_ns"`
	PeakMemory uint64              `json:"peak_memory"` // the highest
	SQLCount   uint64              `json:"sql_count"`
	SQLNs      uint64              `json:"sql_ns"`
	HTTPCount  uint64              `json:"http_count"`
	HTTPNs     uint64              `json:"http_ns"`
	Errors     uint64              `json:"errors"`
	Exceptions uint64              `json:"exceptions"`
	Fatal      uint64              `json:"fatal"` // requests that ended on a fatal error
	Walls      [wallBuckets]uint32 `json:"walls"`
}

func (h *HourStats) add(o *HourStats) {
	h.Requests += o.Requests
	h.WallNs += o.WallNs
	h.CPUNs += o.CPUNs
	h.PeakMemory = max(h.PeakMemory, o.PeakMemory)
	h.SQLCount += o.SQLCount
	h.SQLNs += o.SQLNs
	h.HTTPCount += o.HTTPCount
	h.HTTPNs += o.HTTPNs
	h.Errors += o.Errors
	h.Exceptions += o.Exceptions
	h.Fatal += o.Fatal
	for i, n := range o.Walls {
		h.Walls[i] += n
	}
}

func wallBucket(wallNs uint64) int {
	if wallNs <= wallBucketBase {
		return 0
	}
	i := int(math.Ceil(bucketsPerOctet * math.Log2(float64(wallNs)/wallBucketBase)))
	return min(i, wallBuckets-1)
}

// Percentile reads the wall time under which p (0 to 1) of the requests ended, placing the requests of its bucket
// evenly across it on the log scale.
func (h *HourStats) Percentile(p float64) uint64 {
	if h.Requests == 0 {
		return 0
	}
	rank := max(p*float64(h.Requests), 1)
	var before float64
	for i, n := range h.Walls {
		if n == 0 {
			continue
		}
		if before+float64(n) >= rank {
			if i == 0 {
				return wallBucketBase
			}
			within := (rank - before - 0.5) / float64(n) // 0 to 1 across the bucket
			return uint64(wallBucketBase * math.Pow(2, (float64(i)-1+max(within, 0))/bucketsPerOctet))
		}
		before += float64(n)
	}
	return 0
}

// History is safe for concurrent use.
type History struct {
	mu    sync.Mutex
	keep  time.Duration
	hours map[int64]map[string]*HourStats        // unix hour → endpoint
	days  map[int64]map[string]map[string]uint64 // unix day → endpoint → function → self time, ns
	dirty bool
	// unsited are the endpoints of a file saved before sites were known. The first site seen with one takes over
	// its past, so that an upgrade does not cut the trends.
	unsited map[string]bool
}

func NewHistory(keep time.Duration) *History {
	return &History{keep: keep, hours: map[int64]map[string]*HourStats{}, days: map[int64]map[string]map[string]uint64{}}
}

// idSegment matches the parts of a path that name one thing among many (/order/1234, /user/3f2a…): the history
// groups them, or every product would be an endpoint of its own.
var idSegment = regexp.MustCompile(`^([0-9]+|[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}|[0-9a-fA-F]{16,})$`)

// TrendEndpoint is the endpoint a request counts under in the history.
func TrendEndpoint(endpoint string) string {
	method, path, ok := strings.Cut(endpoint, " ")
	if !ok || !strings.HasPrefix(path, "/") {
		return endpoint
	}
	segments := strings.Split(path, "/")
	for i, s := range segments {
		if idSegment.MatchString(s) {
			segments[i] = "{id}"
		}
	}
	return method + " " + strings.Join(segments, "/")
}

// Record counts one finished request.
func (h *History) Record(at time.Time, s Summary, metrics map[string]float64, functions []Function) {
	stats := &HourStats{Requests: 1, WallNs: s.WallNs, CPUNs: s.CPUNs, PeakMemory: s.PeakMemory,
		SQLCount: uint64(metrics["sql.count"]), SQLNs: uint64(metrics["sql.time"]),
		HTTPCount: uint64(metrics["http.count"]), HTTPNs: uint64(metrics["http.time"]),
		Errors: s.Errors, Exceptions: s.Exceptions}
	if s.Fatal {
		stats.Fatal = 1
	}
	stats.Walls[wallBucket(s.WallNs)] = 1
	ep := siteEndpoint{site: s.Site, endpoint: TrendEndpoint(s.Endpoint)}
	endpoint := ep.historyKey()
	hour, day := at.Unix()/3600, at.Unix()/86400

	h.mu.Lock()
	defer h.mu.Unlock()
	h.dirty = true
	h.adoptUnsited(ep)
	byEndpoint := h.hours[hour]
	if byEndpoint == nil {
		byEndpoint = map[string]*HourStats{}
		h.hours[hour] = byEndpoint
	}
	if byEndpoint[endpoint] == nil && len(byEndpoint) >= maxHistoryEndpoints {
		endpoint = otherEndpoints
	}
	if byEndpoint[endpoint] == nil {
		byEndpoint[endpoint] = &HourStats{}
	}
	byEndpoint[endpoint].add(stats)

	if h.days[day] == nil {
		h.days[day] = map[string]map[string]uint64{}
	}
	selfTimes := h.days[day][endpoint]
	if selfTimes == nil {
		selfTimes = map[string]uint64{}
		h.days[day][endpoint] = selfTimes
	}
	for _, f := range functions {
		if f.SelfNs > 0 {
			selfTimes[f.Name] += f.SelfNs
		}
	}
	// Pruned at twice the bound, so that it happens once in a while rather than on every request.
	if len(selfTimes) > 2*keptDayFunctions {
		names := slices.SortedFunc(maps.Keys(selfTimes), func(a, b string) int { return cmp.Compare(selfTimes[b], selfTimes[a]) })
		for _, name := range names[keptDayFunctions:] {
			delete(selfTimes, name)
		}
	}
}

// adoptUnsited gives a site the past its endpoint has in a file saved before sites were known.
func (h *History) adoptUnsited(ep siteEndpoint) {
	if ep.site == "" || !h.unsited[ep.endpoint] {
		return
	}
	delete(h.unsited, ep.endpoint)
	for _, byEndpoint := range h.hours {
		if past := byEndpoint[ep.endpoint]; past != nil && byEndpoint[ep.historyKey()] == nil {
			byEndpoint[ep.historyKey()] = past
			delete(byEndpoint, ep.endpoint)
		}
	}
	for _, byEndpoint := range h.days {
		if past := byEndpoint[ep.endpoint]; past != nil && byEndpoint[ep.historyKey()] == nil {
			byEndpoint[ep.historyKey()] = past
			delete(byEndpoint, ep.endpoint)
		}
	}
}

// prune forgets what is older than the history keeps.
func (h *History) prune(now time.Time) {
	oldest := now.Add(-h.keep).Unix()
	for hour := range h.hours {
		if hour*3600+3600 <= oldest {
			delete(h.hours, hour)
			h.dirty = true
		}
	}
	for day := range h.days {
		if day*86400+86400 <= oldest {
			delete(h.days, day)
			h.dirty = true
		}
	}
}

// historyFile is the format on disk. Fields are added, never renamed.
type historyFile struct {
	Hours map[int64]map[string]*HourStats        `json:"hours"`
	Days  map[int64]map[string]map[string]uint64 `json:"days"`
	// Sited is set since the keys name the site, see siteEndpoint.historyKey.
	Sited bool `json:"sited"`
}

// historyFileName must not end like the saved profiles (savedSuffix), or they would load it as one.
const historyFileName = "history.gz"

// Load reads the history saved in dir; a missing file is an empty history.
func (h *History) Load(dir string) error {
	f, err := os.Open(filepath.Join(dir, historyFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	var saved historyFile
	if err := json.NewDecoder(gz).Decode(&saved); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if saved.Hours != nil {
		h.hours = saved.Hours
	}
	if saved.Days != nil {
		h.days = saved.Days
	}
	if !saved.Sited {
		h.unsited = map[string]bool{}
		for _, byEndpoint := range h.hours {
			for endpoint := range byEndpoint {
				h.unsited[endpoint] = endpoint != otherEndpoints
			}
		}
	}
	return nil
}

// Save writes the history to dir when it changed, replacing the previous file at once.
func (h *History) Save(dir string, now time.Time) error {
	h.mu.Lock()
	h.prune(now)
	if !h.dirty {
		h.mu.Unlock()
		return nil
	}
	h.dirty = false
	data, err := json.Marshal(historyFile{Hours: h.hours, Days: h.days, Sited: true})
	h.mu.Unlock()
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".history-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	gz := gzip.NewWriter(tmp)
	if _, err := gz.Write(data); err != nil {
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
	return os.Rename(tmp.Name(), filepath.Join(dir, historyFileName))
}

// RecordHistory counts in h the requests that ended since the last call. A request that never ended (its process
// died) is left out: its times are not those of the endpoint.
func (s *Store) RecordHistory(h *History) {
	s.mu.Lock()
	var ended []uint64
	for _, id := range s.order {
		r := s.requests[id]
		if r.inHistory || r.State(s.now()) == StateRunning {
			continue
		}
		r.inHistory = true
		if r.Done && r.begun {
			ended = append(ended, id)
		}
	}
	s.mu.Unlock()
	for _, id := range ended {
		summary, metrics, functions, ok := s.requestMeasures(id)
		if ok {
			h.Record(summary.Start, summary, metrics, functions)
		}
	}
}

// KeepHistory records the ended requests every few seconds and, with a dir, saves the history there now and then,
// until stop is closed; then it records and saves a last time.
func (s *Store) KeepHistory(h *History, dir string, stop <-chan struct{}) {
	record := time.NewTicker(5 * time.Second)
	defer record.Stop()
	lastSave := s.now()
	save := func() {
		if dir == "" {
			return
		}
		if err := h.Save(dir, s.now()); err != nil {
			log.Printf("cannot save the history: %v", err)
		}
		lastSave = s.now()
	}
	for {
		select {
		case <-stop:
			s.RecordHistory(h)
			save()
			return
		case <-record.C:
			s.RecordHistory(h)
			if s.now().Sub(lastSave) >= time.Minute {
				save()
			}
		}
	}
}
