package alert

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/assert"
	"github.com/blackmorth/nebula-php-profiler/agent/internal/profile"
	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

func request(s *profile.Store, id uint64, uri string, wall time.Duration, sites ...protocol.ErrorSite) {
	s.Apply(&protocol.RequestBegin{RequestID: id, SAPI: "fpm-fcgi", Method: "GET", URI: uri, IntervalNs: 1_000_000})
	if len(sites) > 0 {
		s.Apply(&protocol.Errors{RequestID: id, Entries: sites})
	}
	s.Apply(&protocol.RequestEnd{RequestID: id, WallNs: uint64(wall)})
}

var t0 = time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)

func kinds(alerts []Alert) string {
	var out []string
	for _, a := range alerts {
		out = append(out, a.Kind+" "+a.Subject)
	}
	return strings.Join(out, ", ")
}

func TestASlowerEndpointAlertsOncePerPeriod(t *testing.T) {
	s := profile.NewStore(100)
	for i := uint64(1); i <= 10; i++ {
		wall := 10 * time.Millisecond
		if i > 5 {
			wall = 25 * time.Millisecond
		}
		request(s, i, "/cart", wall)
	}
	w := NewWatcher(Config{SlowerPct: 30, Every: time.Hour, LinkBase: "http://127.0.0.1:8082/"}, s)
	got := w.Check(t0)
	if len(got) != 1 || got[0].Title != "GET /cart is 150% slower" || got[0].Link != "http://127.0.0.1:8082/#endpoints" {
		t.Fatalf("first check: %+v", got)
	}
	if again := w.Check(t0.Add(30 * time.Minute)); len(again) != 0 {
		t.Errorf("within the hour: %s", kinds(again))
	}
	if later := w.Check(t0.Add(61 * time.Minute)); kinds(later) != "regression GET /cart" {
		t.Errorf("after the hour: %s", kinds(later))
	}
}

func TestOnlyFatalErrorsSeenAfterStartAlert(t *testing.T) {
	s := profile.NewStore(100)
	old := protocol.ErrorSite{Kind: protocol.ErrorKindPHP, Type: 1, Count: 1, Message: "Out of memory", File: "/app/a.php", Line: 3}
	request(s, 1, "/", time.Millisecond, old)
	w := NewWatcher(Config{SlowerPct: 30, Every: time.Hour}, s)
	if got := w.Check(t0); len(got) != 0 {
		t.Fatalf("an error held before watching alerted: %s", kinds(got))
	}
	fresh := protocol.ErrorSite{Kind: protocol.ErrorKindPHP, Type: 1, Count: 1,
		Message: "Uncaught Error: Call to undefined function f()\nStack trace:", File: "/app/b.php", Line: 9}
	request(s, 2, "/", time.Millisecond, fresh, old)
	got := w.Check(t0.Add(time.Minute))
	if kinds(got) != "fatal /app/b.php:9 E_ERROR" || got[0].Title != "Fatal error: Uncaught Error: Call to undefined function f()" {
		t.Fatalf("new fatal: %+v", got)
	}
	request(s, 3, "/", time.Millisecond, fresh)
	if got := w.Check(t0.Add(3 * time.Hour)); len(got) != 0 {
		t.Errorf("a known fatal error alerted again: %s", kinds(got))
	}
}

func TestBudgetsAreCheckedOnNewRequests(t *testing.T) {
	rules, err := assert.Parse(strings.NewReader("\"GET /cart\":\n  wall: < 15ms\n"))
	if err != nil {
		t.Fatal(err)
	}
	s := profile.NewStore(100)
	request(s, 1, "/cart", 40*time.Millisecond)
	w := NewWatcher(Config{SlowerPct: 30, Every: time.Hour, Budgets: rules}, s)
	if got := w.Check(t0); len(got) != 0 {
		t.Fatalf("a request held before watching alerted: %s", kinds(got))
	}
	request(s, 2, "/cart", 10*time.Millisecond)
	request(s, 3, "/cart", 30*time.Millisecond)
	got := w.Check(t0.Add(time.Minute))
	if kinds(got) != "budget GET /cart wall" || got[0].Detail != "Measured 30.0 ms on GET /cart." {
		t.Fatalf("over budget: %+v", got)
	}
	request(s, 4, "/cart", 30*time.Millisecond)
	if got := w.Check(t0.Add(2 * time.Minute)); len(got) != 0 {
		t.Errorf("within the hour: %s", kinds(got))
	}
}

func TestMessagesInEachFormat(t *testing.T) {
	type received struct {
		header http.Header
		body   string
	}
	var got []received
	hook := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, received{r.Header.Clone(), string(body)})
	}))
	defer hook.Close()
	a := Alert{Kind: "fatal", Subject: "s", Title: "Fatal error: boom", Detail: "/app/a.php:3, in 1 request(s).", Link: "http://n/#errors"}

	for _, format := range []Format{FormatText, FormatSlack, FormatJSON} {
		w := NewWatcher(Config{Webhook: hook.URL, Format: format}, profile.NewStore(1))
		if err := w.send(a); err != nil {
			t.Fatalf("%s: %v", format, err)
		}
	}
	if h := got[0].header; h.Get("Title") != "Nebula: Fatal error: boom" || h.Get("Click") != "http://n/#errors" ||
		got[0].body != "/app/a.php:3, in 1 request(s).\nhttp://n/#errors" {
		t.Errorf("text: %v %q", got[0].header, got[0].body)
	}
	var slack map[string]string
	if json.Unmarshal([]byte(got[1].body), &slack) != nil || slack["text"] != "*Fatal error: boom*\n/app/a.php:3, in 1 request(s).\nhttp://n/#errors" {
		t.Errorf("slack: %q", got[1].body)
	}
	var back Alert
	if json.Unmarshal([]byte(got[2].body), &back) != nil || back != a {
		t.Errorf("json: %q", got[2].body)
	}
}

func TestAFailingWebhookIsAnError(t *testing.T) {
	hook := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.WriteHeader(http.StatusForbidden)
	}))
	defer hook.Close()
	w := NewWatcher(Config{Webhook: hook.URL, Format: FormatText}, profile.NewStore(1))
	if err := w.send(Alert{Title: "t"}); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("err: %v", err)
	}
}
