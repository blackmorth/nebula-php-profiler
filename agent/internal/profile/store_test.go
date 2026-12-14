package profile

import (
	"strings"
	"testing"
	"time"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

const ms = uint64(1_000_000)

func begin(s *Store, id uint64, method, uri string) {
	s.Apply(&protocol.RequestBegin{RequestID: id, PID: 10, IntervalNs: ms, StartUnixNs: 1, SAPI: "fpm-fcgi", Method: method, URI: uri})
}

func sample(s *Store, id uint64, weight uint32, cpu uint64, frames ...string) {
	s.Apply(&protocol.Sample{RequestID: id, Weight: weight, CPUNs: cpu, Frames: frames})
}

func end(s *Store, id, wall uint64) {
	s.Apply(&protocol.RequestEnd{RequestID: id, WallNs: wall, CPUNs: wall / 2, Status: 200})
}

func TestProfileChargesTicksAndCPUToStacks(t *testing.T) {
	s := NewStore(10)
	begin(s, 1, "GET", "/shop?page=2")
	sample(s, 1, 3, 2*ms, "{main}", "Kernel::handle", "Repo::find")
	sample(s, 1, 1, 3*ms, "{main}", "Kernel::handle", "render")
	sample(s, 1, 2, 5*ms, "{main}", "Kernel::handle", "Repo::find")
	end(s, 1, 7*ms)

	p := s.Profile(Selector{})
	if p.Requests != 1 || p.SampledNs != 6*ms || p.WallNs != 7*ms {
		t.Fatalf("profile totals: %+v", p)
	}
	main := p.Tree.Children[0]
	kernel := main.Children[0]
	find := kernel.Children[0]
	if find.Name != "Repo::find" || find.WallNs != 5*ms || find.SelfNs != 5*ms || find.CPUNs != 4*ms {
		t.Errorf("Repo::find node: %+v", find)
	}
	if kernel.SelfNs != 0 || kernel.WallNs != 6*ms {
		t.Errorf("Kernel::handle node: %+v", kernel)
	}
	if render := kernel.Children[1]; render.Name != "render" || render.CPUNs != 1*ms {
		t.Errorf("render node: %+v", render)
	}
}

func TestFunctionsMergeSamplesAndCallCounts(t *testing.T) {
	s := NewStore(10)
	begin(s, 1, "GET", "/")
	sample(s, 1, 4, 0, "{main}", "fib", "fib", "fib")
	s.Apply(&protocol.CallStats{RequestID: 1, Entries: []protocol.CallStat{{Name: "fib", Calls: 300, WallNs: 4 * ms, SelfNs: 4 * ms, MaxNs: ms}}})
	s.Apply(&protocol.CallStats{RequestID: 1, Entries: []protocol.CallStat{{Name: "fib", Calls: 100, WallNs: ms, SelfNs: ms, MaxNs: 2 * ms}}})
	end(s, 1, 4*ms)

	fns := s.Functions(Selector{})
	if fns[0].Name != "fib" {
		t.Fatalf("first function: %+v", fns[0])
	}
	fib := fns[0]
	if fib.SelfNs != 4*ms || fib.InclusiveNs != 4*ms {
		t.Errorf("recursion must not count the time three times: %+v", fib)
	}
	if fib.Calls != 400 || fib.MaxCallNs != 2*ms {
		t.Errorf("call counts from two datagrams must add up: %+v", fib)
	}
}

func TestSelectorsAndEndpoints(t *testing.T) {
	s := NewStore(10)
	for id, uri := range map[uint64]string{1: "/a?x=1", 2: "/a?x=2", 3: "/b"} {
		begin(s, id, "GET", uri)
		sample(s, id, 1, 0, "{main}")
		end(s, id, id*ms)
	}
	if got := s.Profile(Selector{Endpoint: "GET /a"}).Requests; got != 2 {
		t.Errorf("endpoint selector: %d requests", got)
	}
	if got := s.Profile(Selector{IDs: []uint64{3, 99}}).Requests; got != 1 {
		t.Errorf("id selector: %d requests", got)
	}
	eps := s.Endpoints()
	if len(eps) != 2 || eps[0].Endpoint != "GET /a" || eps[0].Requests != 2 || eps[0].MaxWallNs != 2*ms {
		t.Errorf("endpoints: %+v", eps)
	}
}

func TestStoreEvictsOldestRequests(t *testing.T) {
	s := NewStore(2)
	for id := uint64(1); id <= 3; id++ {
		begin(s, id, "GET", "/")
	}
	list := s.Requests(Selector{}, 0)
	if len(list) != 2 || list[0].ID != "3" || list[1].ID != "2" {
		t.Errorf("requests after eviction: %+v", list)
	}
}

func TestCollapsedOutput(t *testing.T) {
	s := NewStore(10)
	begin(s, 1, "", "/cli.php")
	sample(s, 1, 2, 0, "{main}", "a b;c")
	var out strings.Builder
	if err := s.WriteCollapsed(&out, Selector{}); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "{main};a_b:c 2000\n"; got != want {
		t.Errorf("collapsed: %q, want %q", got, want)
	}
}

func TestEndpointOf(t *testing.T) {
	cases := map[[2]string]string{
		{"GET", "/p?id=3"}:           "GET /p",
		{"", "/var/www/bin/console"}: "/var/www/bin/console",
		{"", "job App\\Mail?x#1"}:    "job App\\Mail?x#1",
		{"POST", "/api/items/"}:      "POST /api/items/",
		{"GET", "/weird%zz?x"}:       "GET /weird%zz",
	}
	for in, want := range cases {
		if got := EndpointOf(in[0], in[1]); got != want {
			t.Errorf("EndpointOf(%q, %q) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

func TestRequestStates(t *testing.T) {
	clock := time.Unix(1000, 0)
	s := NewStore(10)
	s.now = func() time.Time { return clock }
	state := func(id uint64) string {
		r, _ := s.Request(id)
		return r.State
	}

	begin(s, 1, "", "worker.php")
	clock = clock.Add(2 * time.Second)
	s.Apply(&protocol.Heartbeat{RequestID: 1})
	clock = clock.Add(2 * time.Second)
	if got := state(1); got != StateRunning {
		t.Errorf("request with a recent heartbeat: %s, want running", got)
	}
	if r, _ := s.Request(1); r.ElapsedNs != uint64(2*time.Second) {
		t.Errorf("elapsed until the last message: %d", r.ElapsedNs)
	}
	clock = clock.Add(2 * time.Second)
	if got := state(1); got != StateInterrupted {
		t.Errorf("request silent for 4s: %s, want interrupted", got)
	}

	// An FPM worker that died mid-request and whose pid serves the next one.
	begin(s, 2, "GET", "/a")
	begin(s, 3, "GET", "/b")
	if got := state(2); got != StateInterrupted {
		t.Errorf("request superseded by its process: %s, want interrupted", got)
	}
	end(s, 3, 5*ms)
	if got := state(3); got != StateDone {
		t.Errorf("finished request: %s, want done", got)
	}
}

func TestAReusedIDStartsANewRequest(t *testing.T) {
	s := NewStore(10)
	s.Apply(&protocol.RequestBegin{RequestID: 5, Method: "GET", URI: "/old", IntervalNs: 1_000_000})
	s.Apply(&protocol.Sample{RequestID: 5, Weight: 4, Frames: []string{"{main}", "oldWork"}})
	s.Apply(&protocol.RequestEnd{RequestID: 5, WallNs: 4_000_000})
	// PHP restarted: the same thread id and counter value name another request.
	s.Apply(&protocol.RequestBegin{RequestID: 5, Method: "GET", URI: "/new", IntervalNs: 1_000_000})
	got, _ := s.Request(5)
	if got.URI != "/new" || got.Done || got.Samples != 0 {
		t.Errorf("the new request must not inherit the old one: %+v", got)
	}
	if n := len(s.Requests(Selector{}, 0)); n != 1 {
		t.Errorf("requests listed: %d, want 1", n)
	}
}

func TestEndpointTrendFlagsASlowerEndpoint(t *testing.T) {
	s := NewStore(100)
	walls := []uint64{30, 10, 11, 10, 12, 10, 20, 21, 19, 22, 20, 20} // a cold start, then twice as slow
	for i, w := range walls {
		begin(s, uint64(i+1), "GET", "/shop")
		end(s, uint64(i+1), w*ms)
	}
	begin(s, 99, "GET", "/few")
	end(s, 99, 5*ms)
	stats := map[string]EndpointStats{}
	for _, e := range s.Endpoints() {
		stats[e.Endpoint] = e
	}
	shop := stats["GET /shop"]
	if len(shop.Trend) != len(walls) || shop.Trend[0] != 30*ms || shop.Trend[len(walls)-1] != 20*ms {
		t.Errorf("trend in the order of the requests: %v", shop.Trend)
	}
	if shop.ChangePct != 82 { // median 11 ms, then 20 ms
		t.Errorf("change: %d%%, want 82%%", shop.ChangePct)
	}
	if few := stats["GET /few"]; few.ChangePct != 0 || len(few.Trend) != 1 {
		t.Errorf("too few requests to tell a change: %+v", few)
	}
}

func TestACalledRequestNamesItsCaller(t *testing.T) {
	s := NewStore(10)
	s.Apply(&protocol.RequestBegin{RequestID: 2, SAPI: "fpm-fcgi", Method: "GET", URI: "/stock", IntervalNs: 1_000_000})
	s.Apply(&protocol.Facts{RequestID: 2, Entries: []protocol.Fact{{Key: "parent", Value: "7533852034"}}})
	s.Apply(&protocol.RequestEnd{RequestID: 2, WallNs: 1_000_000})
	if got := s.Requests(Selector{}, 10)[0].Parent; got != "7533852034" {
		t.Errorf("parent: %q", got)
	}
}
