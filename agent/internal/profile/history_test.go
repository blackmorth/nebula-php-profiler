package profile

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

var monday = time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)

func record(h *History, at time.Time, endpoint string, wall time.Duration, functions ...Function) {
	h.Record(at, Summary{Endpoint: endpoint, WallNs: uint64(wall), CPUNs: uint64(wall / 2)},
		map[string]float64{"sql.count": 3}, functions)
}

func TestPercentilesAreCloseEnough(t *testing.T) {
	stats := &HourStats{}
	for i := 1; i <= 1000; i++ {
		one := &HourStats{Requests: 1}
		one.Walls[wallBucket(uint64(i)*uint64(time.Millisecond))] = 1
		stats.add(one)
	}
	for p, exact := range map[float64]float64{0.5: 500e6, 0.95: 950e6} {
		got := float64(stats.Percentile(p))
		if math.Abs(got/exact-1) > 0.03 {
			t.Errorf("p%v: %v, exact %v", p*100, got, exact)
		}
	}
	if wallBucket(1) != 0 || wallBucket(math.MaxUint64) != wallBuckets-1 {
		t.Error("bucket bounds")
	}
}

func TestPathsOfOneThingAmongManyAreGrouped(t *testing.T) {
	for in, want := range map[string]string{
		"GET /product/1234/reviews":                   "GET /product/{id}/reviews",
		"GET /u/3f2a1c9e-1b2c-4d5e-8f90-123456789abc": "GET /u/{id}",
		"POST /files/0123456789abcdef0123":            "POST /files/{id}",
		"GET /v2/blog":                                "GET /v2/blog",
		"/srv/app/bin/console":                        "/srv/app/bin/console",
	} {
		if got := TrendEndpoint(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}

func TestAnEndpointThisWeekAgainstLastWeek(t *testing.T) {
	h := NewHistory(30 * 24 * time.Hour)
	for i := range 20 {
		record(h, monday.Add(time.Duration(i)*time.Hour), "GET /cart/12", 10*time.Millisecond)
		record(h, monday.Add(7*24*time.Hour+time.Duration(i)*time.Hour), "GET /cart/13", 20*time.Millisecond)
	}
	record(h, monday.Add(8*24*time.Hour), "GET /", time.Millisecond)
	now := monday.Add(14*24*time.Hour - time.Minute)

	trends := h.Endpoints(now, 7*24*time.Hour)
	if len(trends) != 2 || trends[0].Endpoint != "GET /cart/{id}" || trends[1].Endpoint != "GET /" {
		t.Fatalf("endpoints: %+v", trends)
	}
	cart := trends[0]
	if cart.Now.Requests != 20 || cart.Before.Requests != 20 || cart.Now.SQLPerRequest != 3 || cart.ChangePct == nil || *cart.ChangePct < 80 || *cart.ChangePct > 120 {
		t.Errorf("cart: %+v change %v", cart, cart.ChangePct)
	}
	if len(cart.Medians) != trendSlices || cart.Medians[0] == 0 || cart.Medians[trendSlices-1] != 0 {
		t.Errorf("medians: %v", cart.Medians)
	}
	if trends[1].ChangePct != nil {
		t.Error("an endpoint new this week has no change")
	}
}

func TestTheCourseOfAnEndpointNamesTheFunctionsThatGrew(t *testing.T) {
	h := NewHistory(30 * 24 * time.Hour)
	record(h, monday.Add(time.Hour), "GET /cart", 10*time.Millisecond,
		Function{Name: "PDO::query", SelfNs: 5e6}, Function{Name: "App\\Cart::total", SelfNs: 1e6})
	record(h, monday.Add(24*time.Hour+2*time.Hour), "GET /cart", 30*time.Millisecond,
		Function{Name: "PDO::query", SelfNs: 5e6}, Function{Name: "App\\Cart::total", SelfNs: 21e6})
	now := monday.Add(24*time.Hour + 23*time.Hour)

	course := h.Course("", "GET /cart", now, 24*time.Hour)
	if course.StepHours != 1 || len(course.Points) != 24 || course.Points[2].Requests != 1 || course.Points[2].Start != monday.Add(26*time.Hour) {
		t.Errorf("points: %+v", course.Points)
	}
	if course.Functions[0] != (FunctionTrend{Name: "App\\Cart::total", NowNs: 21e6, BeforeNs: 1e6}) {
		t.Errorf("functions: %+v", course.Functions)
	}
	if month := h.Course("", "GET /cart", now, 30*24*time.Hour); month.StepHours != 5 || len(month.Points) != 144 {
		t.Errorf("a month: step %d, %d points", month.StepHours, len(month.Points))
	}
}

func TestTheHistoryIsBounded(t *testing.T) {
	h := NewHistory(2 * 24 * time.Hour)
	for i := range maxHistoryEndpoints + 5 {
		record(h, monday, fmt.Sprintf("GET /page-%d", i), time.Millisecond)
	}
	if n := len(h.hours[monday.Unix()/3600]); n != maxHistoryEndpoints+1 {
		t.Errorf("%d endpoints in an hour", n)
	}
	if other := h.hours[monday.Unix()/3600][otherEndpoints]; other == nil || other.Requests != 5 {
		t.Errorf("other: %+v", other)
	}
	for i := range 3 * keptDayFunctions {
		record(h, monday, "GET /f", time.Millisecond, Function{Name: fmt.Sprint("f", i), SelfNs: uint64(i + 1)})
	}
	if n := len(h.days[monday.Unix()/86400]["GET /f"]); n > 2*keptDayFunctions {
		t.Errorf("%d functions kept", n)
	}
	h.mu.Lock()
	h.prune(monday.Add(3 * 24 * time.Hour))
	h.mu.Unlock()
	if len(h.hours) != 0 || len(h.days) != 0 {
		t.Error("older than kept")
	}
}

func TestTheHistorySurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	h := NewHistory(30 * 24 * time.Hour)
	record(h, monday, "GET /", 3*time.Millisecond, Function{Name: "main", SelfNs: 3e6})
	if err := h.Save(dir, monday); err != nil {
		t.Fatal(err)
	}
	again := NewHistory(30 * 24 * time.Hour)
	if err := again.Load(dir); err != nil {
		t.Fatal(err)
	}
	got := again.Endpoints(monday.Add(time.Minute), 24*time.Hour)
	if len(got) != 1 || got[0].Now.Requests != 1 || again.days[monday.Unix()/86400]["GET /"]["main"] != 3e6 {
		t.Errorf("loaded: %+v", got)
	}
	if strings.HasSuffix(historyFileName, savedSuffix) {
		t.Error("the history would load as a saved profile")
	}
	if err := NewHistory(time.Hour).Load(t.TempDir()); err != nil {
		t.Errorf("no file yet: %v", err)
	}
}

func TestEndedRequestsAreRecordedOnce(t *testing.T) {
	s := NewStore(10)
	h := NewHistory(30 * 24 * time.Hour)
	start := uint64(monday.UnixNano())
	s.Apply(&protocol.RequestBegin{RequestID: 1, SAPI: "fpm-fcgi", Method: "GET", URI: "/a?x=1", IntervalNs: 1_000_000, StartUnixNs: start})
	s.Apply(&protocol.RequestEnd{RequestID: 1, WallNs: 2_000_000})
	s.Apply(&protocol.RequestBegin{RequestID: 2, SAPI: "fpm-fcgi", Method: "GET", URI: "/a", IntervalNs: 1_000_000, StartUnixNs: start})
	s.RecordHistory(h)
	s.RecordHistory(h)
	got := h.Endpoints(monday.Add(time.Minute), time.Hour)
	if len(got) != 1 || got[0].Endpoint != "GET /a" || got[0].Now.Requests != 1 {
		t.Errorf("recorded: %+v", got)
	}
}
