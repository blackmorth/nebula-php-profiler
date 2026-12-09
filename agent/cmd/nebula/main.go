// nebula profiles a URL from the command line and checks it against performance budgets, for a terminal or a
// CI job:
//
//	nebula curl https://staging.example.org/products
//	nebula curl --assert .nebula.yaml https://staging.example.org/products   # exit status 1 when over budget
//
// The request carries the trigger header; the PHP extension answers with the id of its profile
// (X-Nebula-Request), which the agent's API then serves.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/assert"
	"github.com/blackmorth/nebula-php-profiler/agent/internal/profile"
)

var version = "dev"

const usage = `Usage: nebula curl [options] URL

Sends a profiled request to URL, waits for its profile in the agent and prints a summary: time, SQL queries,
HTTP calls, loops, slowest functions, recommendations. With --assert, checks the budgets of a .nebula.yaml file
and exits with status 1 when one is exceeded.

Options:
`

type headers []string

func (h *headers) String() string     { return strings.Join(*h, ", ") }
func (h *headers) Set(v string) error { *h = append(*h, v); return nil }

func main() {
	if len(os.Args) < 2 || os.Args[1] != "curl" {
		if len(os.Args) >= 2 && (os.Args[1] == "-version" || os.Args[1] == "--version") {
			fmt.Println("nebula", version)
			return
		}
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	fs := flag.NewFlagSet("curl", flag.ExitOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage); fs.PrintDefaults() }
	agent := fs.String("agent", envOr("NEBULA_AGENT", "http://127.0.0.1:8082"), "address of the agent's interface (NEBULA_AGENT)")
	key := fs.String("key", envOr("NEBULA_TRIGGER_KEY", "1"), "value of the X-Nebula-Profile header: nebula.trigger_key when set (NEBULA_TRIGGER_KEY)")
	budget := fs.String("assert", "", "budget file to check, .nebula.yaml format")
	method := fs.String("X", "GET", "HTTP method")
	data := fs.String("d", "", "request body")
	runs := fs.Int("n", 1, "requests to send; budgets apply to the median")
	asJSON := fs.Bool("json", false, "print the measured metrics and results as JSON")
	timeout := fs.Duration("timeout", 30*time.Second, "time to wait for the response and for its profile")
	var extra headers
	fs.Var(&extra, "H", "extra request header, \"Name: value\" (repeatable)")
	fs.Parse(os.Args[2:])
	if fs.NArg() != 1 {
		fs.Usage()
		os.Exit(2)
	}
	target := fs.Arg(0)

	var rules []assert.Rule
	if *budget != "" {
		f, err := os.Open(*budget)
		if err != nil {
			fail(err)
		}
		rules, err = assert.Parse(f)
		f.Close()
		if err != nil {
			fail(fmt.Errorf("%s: %w", *budget, err))
		}
	}

	client := &client{agent: strings.TrimRight(*agent, "/"), password: os.Getenv("NEBULA_UI_PASSWORD"), http: &http.Client{Timeout: *timeout}}
	var measures []measure
	for i := 0; i < max(1, *runs); i++ {
		id, status, err := sendProfiled(client.http, *method, target, *data, *key, extra)
		if err != nil {
			fail(err)
		}
		m, err := client.collect(id, *timeout)
		if err != nil {
			fail(err)
		}
		m.HTTPStatus = status
		measures = append(measures, m)
	}
	m := median(measures)
	results := assert.Check(rules, m.Summary.Endpoint, m.Metrics)

	if *asJSON {
		json.NewEncoder(os.Stdout).Encode(map[string]any{"request": m.Summary, "metrics": m.Metrics, "results": results,
			"recommendations": m.Recommendations, "link": m.Link})
	} else {
		printReport(os.Stdout, m, results, len(measures))
	}
	for _, r := range results {
		if !r.Passed {
			os.Exit(1)
		}
	}
}

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "nebula:", err)
	os.Exit(2)
}

// sendProfiled sends the request with the trigger header and returns the id of its profile.
func sendProfiled(c *http.Client, method, target, body, key string, extra headers) (string, int, error) {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, target, reader)
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("X-Nebula-Profile", key)
	req.Header.Set("User-Agent", "nebula/"+version)
	for _, h := range extra {
		name, value, ok := strings.Cut(h, ":")
		if !ok {
			return "", 0, fmt.Errorf("header %q: expected \"Name: value\"", h)
		}
		req.Header.Set(strings.TrimSpace(name), strings.TrimSpace(value))
	}
	res, err := c.Do(req)
	if err != nil {
		return "", 0, err
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	id := res.Header.Get("X-Nebula-Request")
	if id == "" {
		return "", res.StatusCode, errors.New("the response has no X-Nebula-Request header: the request was not profiled. " +
			"Is the extension loaded, and does --key match nebula.trigger_key?")
	}
	return id, res.StatusCode, nil
}

type client struct {
	agent    string
	password string
	http     *http.Client
}

func (c *client) get(path string, into any) error {
	req, err := http.NewRequest(http.MethodGet, c.agent+path, nil)
	if err != nil {
		return err
	}
	if c.password != "" {
		req.SetBasicAuth("nebula", c.password)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("agent: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("agent: GET %s: %s", path, res.Status)
	}
	return json.NewDecoder(res.Body).Decode(into)
}

type measure struct {
	Summary         profile.Summary
	IO              profile.IOReport
	Functions       []profile.Function
	Recommendations []profile.Recommendation
	Metrics         map[string]float64
	HTTPStatus      int
	Link            string
}

// collect waits until the agent holds the finished profile, then reads it.
func (c *client) collect(id string, timeout time.Duration) (measure, error) {
	var m measure
	deadline := time.Now().Add(timeout)
	for {
		err := c.get("/api/requests/"+id, &m.Summary)
		if err == nil && m.Summary.Done {
			break
		}
		if time.Now().After(deadline) {
			if err == nil {
				err = errors.New("the profile did not end in time")
			}
			return m, fmt.Errorf("request %s: %w", id, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	q := "?requests=" + url.QueryEscape(id)
	if err := c.get("/api/io"+q, &m.IO); err != nil {
		return m, err
	}
	if err := c.get("/api/functions"+q, &m.Functions); err != nil {
		return m, err
	}
	if err := c.get("/api/recommendations"+q, &m.Recommendations); err != nil {
		return m, err
	}
	m.Link = c.agent + "/#flame&request=" + id
	m.Metrics = metricsOf(m)
	return m, nil
}

func metricsOf(m measure) map[string]float64 {
	out := map[string]float64{
		"wall": float64(m.Summary.WallNs), "cpu": float64(m.Summary.CPUNs), "memory": float64(m.Summary.PeakMemory),
	}
	for _, t := range m.IO.Totals {
		out[t.Kind+".count"] = float64(t.Count)
		out[t.Kind+".time"] = float64(t.TotalNs)
	}
	loops := 0
	for _, g := range m.IO.Groups {
		if g.Repeated {
			loops++
		}
	}
	out["loops"] = float64(loops)
	for _, f := range m.Functions {
		if f.Calls > 0 {
			out["calls["+f.Name+"]"] = float64(f.Calls)
		}
	}
	return out
}

// median keeps the run whose wall time is the median: its other metrics stay consistent with each other.
func median(ms []measure) measure {
	sorted := append([]measure(nil), ms...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Summary.WallNs < sorted[j].Summary.WallNs })
	return sorted[len(sorted)/2]
}

func printReport(w io.Writer, m measure, results []assert.Result, runs int) {
	s := m.Summary
	fmt.Fprintf(w, "%s %s → %d\n", s.Method, s.URI, m.HTTPStatus)
	label := "Wall"
	if runs > 1 {
		label = fmt.Sprintf("Wall (median of %d)", runs)
	}
	fmt.Fprintf(w, "  %-22s %s\n", label, assert.Format("wall", m.Metrics["wall"]))
	fmt.Fprintf(w, "  %-22s %s\n", "CPU", assert.Format("cpu", m.Metrics["cpu"]))
	fmt.Fprintf(w, "  %-22s %s\n", "Peak memory", assert.Format("memory", m.Metrics["memory"]))
	for _, kind := range []string{"sql", "http", "cache", "queue", "file", "exec", "sleep"} {
		if n := m.Metrics[kind+".count"]; n > 0 {
			fmt.Fprintf(w, "  %-22s %v in %s\n", kindLabel[kind], n, assert.Format("wall", m.Metrics[kind+".time"]))
		}
	}
	for _, g := range m.IO.Groups {
		if g.Repeated {
			fmt.Fprintf(w, "  loop: %d× %s\n        from %s\n", g.MaxPerRequest, truncate(g.Fingerprint, 100), g.Origin)
		}
	}
	if len(m.Functions) > 0 {
		fmt.Fprintln(w, "\nSlowest functions (self time):")
		for i, f := range m.Functions {
			if i == 5 || f.SelfNs == 0 {
				break
			}
			fmt.Fprintf(w, "  %10s  %s\n", assert.Format("wall", float64(f.SelfNs)), truncate(f.Name, 90))
		}
	}
	if len(m.Recommendations) > 0 {
		fmt.Fprintln(w, "\nRecommendations:")
		for _, r := range m.Recommendations {
			fmt.Fprintf(w, "  [%s] %s\n         %s\n", r.Severity, r.Title, r.Fix)
		}
	}
	if len(results) > 0 {
		fmt.Fprintln(w, "\nBudgets:")
		for _, r := range results {
			mark := "ok  "
			if !r.Passed {
				mark = "FAIL"
			}
			fmt.Fprintf(w, "  %s %s %s (measured %s)\n", mark, r.Metric, r.Text, assert.Format(r.Metric, r.Actual))
		}
	}
	fmt.Fprintf(w, "\nProfile: %s\n", m.Link)
}

var kindLabel = map[string]string{"sql": "SQL queries", "http": "HTTP calls", "cache": "Cache calls", "queue": "Queue calls",
	"file": "File reads", "exec": "Commands", "sleep": "Sleeps"}

func truncate(s string, n int) string {
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}
