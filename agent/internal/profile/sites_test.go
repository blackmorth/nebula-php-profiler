package profile

import (
	"slices"
	"testing"
	"time"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

func visit(s *Store, id uint64, host string, wallMs uint64) {
	s.Apply(&protocol.RequestBegin{RequestID: id, SAPI: "fpm-fcgi", Method: "GET", URI: "/", IntervalNs: 1_000_000})
	s.Apply(&protocol.Facts{RequestID: id, Entries: []protocol.Fact{{Key: "site", Value: host}}})
	s.Apply(&protocol.RequestEnd{RequestID: id, WallNs: wallMs * 1_000_000})
}

func TestTheSamePathOfTwoSitesIsTwoEndpoints(t *testing.T) {
	s := NewStore(10)
	visit(s, 1, "shop.test", 200)
	visit(s, 2, "Shop.test:443", 200)
	visit(s, 3, "blog.test", 10)
	if sites := s.Sites(); !slices.Equal(sites, []string{"blog.test", "shop.test"}) {
		t.Errorf("sites: %v", sites)
	}
	endpoints := s.Endpoints()
	if len(endpoints) != 2 || endpoints[0].Site != "shop.test" || endpoints[0].Requests != 2 || endpoints[1].AvgWallNs != 10_000_000 {
		t.Errorf("endpoints: %+v", endpoints)
	}
	if got := s.Requests(Selector{Endpoint: "GET /", Site: "blog.test"}, 0); len(got) != 1 || got[0].ID != "3" {
		t.Errorf("requests of a site: %+v", got)
	}
}

func visitOn(h *History, at time.Time, site string) {
	h.Record(at, Summary{Endpoint: "GET /", Site: site, WallNs: 10_000_000}, nil, []Function{{Name: "f", SelfNs: 1}})
}

func TestTheHistoryKeepsSitesApart(t *testing.T) {
	h := NewHistory(30 * 24 * time.Hour)
	visitOn(h, monday, "shop.test")
	visitOn(h, monday, "shop.test")
	visitOn(h, monday, "blog.test")
	trends := h.Endpoints(monday, 24*time.Hour)
	if len(trends) != 2 || trends[0].Site != "shop.test" || trends[0].Endpoint != "GET /" || trends[0].Now.Requests != 2 {
		t.Errorf("trends: %+v", trends)
	}
	if c := h.Course("blog.test", "GET /", monday, 24*time.Hour); c.Points[23].Requests != 1 || len(c.Functions) != 1 {
		t.Errorf("course: %+v", c)
	}
}

func TestAnUpgradeKeepsTheTrendsOfTheFirstSite(t *testing.T) {
	dir := t.TempDir()
	old := NewHistory(30 * 24 * time.Hour)
	visitOn(old, monday, "")
	old.unsited = nil
	if err := old.Save(dir, monday); err != nil {
		t.Fatal(err)
	}
	later := monday.Add(24 * time.Hour)
	load := func(sited bool) []EndpointTrend {
		h := NewHistory(30 * 24 * time.Hour)
		if err := h.Load(dir); err != nil {
			t.Fatal(err)
		}
		if !sited {
			h.unsited = map[string]bool{"GET /": true} // as Load finds in a file of an older agent
		}
		visitOn(h, later, "shop.test")
		visitOn(h, later, "blog.test")
		return h.Endpoints(later, 24*time.Hour)
	}
	before := func(trends []EndpointTrend, site string) uint64 {
		i := slices.IndexFunc(trends, func(e EndpointTrend) bool { return e.Site == site })
		return trends[i].Before.Requests
	}
	if got := load(false); before(got, "shop.test") != 1 || before(got, "blog.test") != 0 {
		t.Errorf("the first site seen takes over the past: %+v", got)
	}
	if got := load(true); before(got, "shop.test") != 0 {
		t.Errorf("requests without a site (command lines) are nobody's past: %+v", got)
	}
}
