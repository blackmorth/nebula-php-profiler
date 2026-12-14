package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/profile"
	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

const bigID = uint64(4_000_000)<<32 | 1 // a pid near the Linux maximum: beyond 2^53

func testServer(t *testing.T) http.Handler {
	t.Helper()
	store := profile.NewStore(10)
	store.Apply(&protocol.RequestBegin{RequestID: bigID, IntervalNs: 1_000_000, Method: "GET", URI: "/cart?x=1"})
	store.Apply(&protocol.Sample{RequestID: bigID, Weight: 2, Frames: []string{"{main}", "Cart::total"}})
	store.Apply(&protocol.RequestEnd{RequestID: bigID, WallNs: 2_500_000, Status: 200})
	return New(store, profile.NewHistory(24*time.Hour), "test")
}

func get(t *testing.T, h http.Handler, url string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
	return rec
}

func TestRequestIDsTravelAsStrings(t *testing.T) {
	h := testServer(t)
	rec := get(t, h, "/api/requests")
	var list []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	id, ok := list[0]["id"].(string)
	if !ok || id != profile.FormatID(bigID) {
		t.Fatalf("id = %#v, want the string %q", list[0]["id"], profile.FormatID(bigID))
	}
	if rec := get(t, h, "/api/requests/"+id); rec.Code != http.StatusOK {
		t.Errorf("request detail: %d", rec.Code)
	}
	if rec := get(t, h, "/api/requests/123"); rec.Code != http.StatusNotFound {
		t.Errorf("unknown request: %d", rec.Code)
	}
}

func TestAMisspelledParameterIsRefused(t *testing.T) {
	h := testServer(t)
	if rec := get(t, h, "/api/io?request="+profile.FormatID(bigID)); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"request"`) {
		t.Errorf("ignored, it would give the figures of every request: %d %s", rec.Code, rec.Body)
	}
	if rec := get(t, h, "/api/io?site=shop.test&endpoint=GET+/cart"); rec.Code != http.StatusOK {
		t.Errorf("a known one: %d", rec.Code)
	}
}

func TestProfileBySelectors(t *testing.T) {
	h := testServer(t)
	for _, url := range []string{"/api/profile", "/api/profile?endpoint=GET+/cart", "/api/profile?requests=" + profile.FormatID(bigID)} {
		var p profile.Profile
		rec := get(t, h, url)
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatalf("%s: %v", url, err)
		}
		if p.Requests != 1 || p.SampledNs != 2_000_000 {
			t.Errorf("%s: %+v", url, p)
		}
	}
	if rec := get(t, h, "/api/profile?requests=abc"); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid id: %d", rec.Code)
	}
}

func TestCollapsedAndUI(t *testing.T) {
	h := testServer(t)
	if body := get(t, h, "/api/collapsed").Body.String(); body != "{main};Cart::total 2000\n" {
		t.Errorf("collapsed: %q", body)
	}
	if body := get(t, h, "/api/speedscope").Body.String(); !strings.Contains(body, `"name":"Cart::total"`) {
		t.Errorf("speedscope: %q", body)
	}
	if rec := get(t, h, "/api/pprof"); !strings.HasPrefix(rec.Body.String(), "\x1f\x8b") || rec.Header().Get("Content-Disposition") == "" {
		t.Errorf("pprof: not a gzipped download")
	}
	rec := get(t, h, "/")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Nebula") {
		t.Errorf("ui: %d", rec.Code)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Errorf("csp: %q", csp)
	}
}

func TestResetRefusesCrossSiteRequests(t *testing.T) {
	h := testServer(t)
	req := httptest.NewRequest(http.MethodPost, "/api/reset", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("cross-site reset: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/reset", nil))
	if rec.Code != http.StatusForbidden {
		t.Errorf("a reset without the interface's header, as a form of another page sends it: %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/reset", nil)
	req.Header.Set("X-Nebula-Action", "reset")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Errorf("reset: %d", rec.Code)
	}
	if body := get(t, h, "/api/requests").Body.String(); strings.TrimSpace(body) != "[]" {
		t.Errorf("after reset: %s", body)
	}
}

func TestRequirePassword(t *testing.T) {
	h := RequirePassword(testServer(t), "s3cret")
	if rec := get(t, h, "/api/status"); rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
		t.Errorf("without credentials: %d", rec.Code)
	}
	for _, c := range []struct {
		user, pass string
		want       int
	}{{"nebula", "wrong", http.StatusUnauthorized}, {"admin", "s3cret", http.StatusUnauthorized}, {"nebula", "s3cret", http.StatusOK}} {
		req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
		req.SetBasicAuth(c.user, c.pass)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s:%s: got %d, want %d", c.user, c.pass, rec.Code, c.want)
		}
	}
}

func TestIOEndpoint(t *testing.T) {
	rec := get(t, testServer(t), "/api/io?requests="+profile.FormatID(bigID))
	var report profile.IOReport
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &report) != nil || report.Events == nil {
		t.Errorf("GET /api/io: %d %s", rec.Code, rec.Body.String())
	}
}

func TestRequireKnownHostRefusesRebindedNames(t *testing.T) {
	h := RequireKnownHost(testServer(t), []string{"nebula.example.org"})
	for host, want := range map[string]int{
		"127.0.0.1:8082":         http.StatusOK,
		"[::1]:8082":             http.StatusOK,
		"localhost:8082":         http.StatusOK,
		"app.localhost":          http.StatusOK,
		"10.0.0.5:8082":          http.StatusOK, // published from a container
		"Nebula.Example.org":     http.StatusOK,
		"attacker.example.com":   http.StatusMisdirectedRequest,
		"localhost.attacker.com": http.StatusMisdirectedRequest,
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/requests", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("Host %s: %d, want %d", host, rec.Code, want)
		}
	}
}

func TestTrends(t *testing.T) {
	history := profile.NewHistory(24 * time.Hour)
	history.Record(time.Now(), profile.Summary{Endpoint: "GET /cart/7", WallNs: 4e6}, nil, []profile.Function{{Name: "main", SelfNs: 4e6}})
	h := New(profile.NewStore(1), history, "test")

	var trends []profile.EndpointTrend
	if err := json.Unmarshal(get(t, h, "/api/trends?days=1").Body.Bytes(), &trends); err != nil || len(trends) != 1 || trends[0].Endpoint != "GET /cart/{id}" {
		t.Fatalf("trends: %+v %v", trends, err)
	}
	var course profile.EndpointCourse
	if err := json.Unmarshal(get(t, h, "/api/trends/course?days=1&endpoint=GET+/cart/{id}").Body.Bytes(), &course); err != nil ||
		len(course.Points) != 24 || course.Points[23].Requests != 1 || course.Functions[0].Name != "main" {
		t.Errorf("course: %+v %v", course, err)
	}
	if rec := get(t, h, "/api/trends/course"); rec.Code != http.StatusBadRequest {
		t.Errorf("without endpoint: %d", rec.Code)
	}
}
