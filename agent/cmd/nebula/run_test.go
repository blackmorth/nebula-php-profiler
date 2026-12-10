package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/profile"
	"github.com/blackmorth/nebula-php-profiler/agent/internal/scenario"
)

// TestRunOnceKeepsCookiesAndCapturesAndFollowsNoRedirect runs a login scenario against a fake site and a fake
// agent: the session cookie and the captured token must reach the second step, and its redirect must not be
// followed.
func TestRunOnceKeepsCookiesAndCapturesAndFollowsNoRedirect(t *testing.T) {
	var profiled atomic.Int64
	var dashboardSeen atomic.Bool
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Nebula-Profile") != "" {
			w.Header().Set("X-Nebula-Request", fmt.Sprint(100+profiled.Add(1)))
		}
		switch r.URL.Path {
		case "/login":
			if r.Method == http.MethodGet {
				http.SetCookie(w, &http.Cookie{Name: "session", Value: "s1", Path: "/"})
				io.WriteString(w, `<input name="_token" value="tok-42">`)
				return
			}
			body, _ := io.ReadAll(r.Body)
			cookie, err := r.Cookie("session")
			if err != nil || cookie.Value != "s1" || string(body) != "user=demo&_token=tok-42" {
				http.Error(w, "bad login: "+string(body), http.StatusForbidden)
				return
			}
			http.Redirect(w, r, "/dashboard", http.StatusFound)
		case "/dashboard":
			dashboardSeen.Store(true)
		}
	}))
	defer site.Close()
	agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/requests/"):
			json.NewEncoder(w).Encode(profile.Summary{ID: strings.TrimPrefix(r.URL.Path, "/api/requests/"), Done: true, WallNs: 5e6})
		case r.URL.Path == "/api/io":
			io.WriteString(w, `{"totals":[],"groups":[],"events":[]}`)
		default:
			io.WriteString(w, `[]`)
		}
	}))
	defer agent.Close()

	sc, err := scenario.Parse(strings.NewReader(`@base = ` + site.URL + `
### page
# @capture token name="_token" value="([^"]+)"
# @noprofile
GET {{base}}/login

### log in
POST {{base}}/login
Content-Type: application/x-www-form-urlencoded

user=demo&_token={{token}}
`))
	if err != nil {
		t.Fatal(err)
	}
	steps := []stepRun{{step: sc.Steps[0]}, {step: sc.Steps[1]}}
	opts := &common{key: "1", timeout: 5 * time.Second}
	if err := runOnce(sc, nil, steps, &client{agent: agent.URL, http: http.DefaultClient}, opts); err != nil {
		t.Fatal(err)
	}
	if steps[1].status != http.StatusFound {
		t.Errorf("log in: status %d, want the redirect itself (302)", steps[1].status)
	}
	if dashboardSeen.Load() {
		t.Error("the redirect was followed")
	}
	if len(steps[0].measures) != 0 || len(steps[1].measures) != 1 || profiled.Load() != 1 {
		t.Errorf("profiled: %d and %d measures, %d profiled requests; want only the second step", len(steps[0].measures), len(steps[1].measures), profiled.Load())
	}
	if got := steps[1].measures[0].Summary.ID; got != "101" {
		t.Errorf("the step's profile is %q, want the id the site answered", got)
	}
}

func TestHostHeaderReachesTheSite(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, r.Host) }))
	defer site.Close()
	a, err := send(http.DefaultClient, outgoing{method: "GET", url: site.URL, headers: []header{{"Host", "shop.example.org"}}}, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if string(a.body) != "shop.example.org" {
		t.Errorf("the site saw Host %q, want the header's", a.body)
	}
}
