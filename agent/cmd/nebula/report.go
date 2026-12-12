// The report printed after a run, as text or JSON.

package main

import (
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/assert"
	"github.com/blackmorth/nebula-php-profiler/agent/internal/profile"
)

// jsonReport is what --json prints, for scripts and CI.
type jsonReport struct {
	Link            string                   `json:"link"` // the profile in the agent's interface
	Metrics         map[string]float64       `json:"metrics"`
	Recommendations []profile.Recommendation `json:"recommendations"`
	Request         profile.Summary          `json:"request"`
	Called          []profile.Summary        `json:"called"` // the profiled requests it made to other services
	Results         []assert.Result          `json:"results"`
}

func reportOf(m measure, results []assert.Result) jsonReport {
	if results == nil {
		results = []assert.Result{}
	}
	if m.Called == nil {
		m.Called = []profile.Summary{}
	}
	return jsonReport{Link: m.Link, Metrics: m.Metrics, Recommendations: m.Recommendations, Request: m.Summary, Called: m.Called, Results: results}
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
	if s.Errors > 0 {
		fatal := ""
		if s.Fatal {
			fatal = ", one fatal"
		}
		fmt.Fprintf(w, "  %-22s %d%s\n", "PHP errors", s.Errors, fatal)
	}
	if s.Exceptions > 0 {
		fmt.Fprintf(w, "  %-22s %d\n", "Exceptions thrown", s.Exceptions)
	}
	for _, name := range slices.Sorted(maps.Keys(m.Summary.Metrics)) {
		fmt.Fprintf(w, "  %-22s %d\n", truncate(name, 22), m.Summary.Metrics[name])
	}
	for _, c := range m.Called {
		fmt.Fprintf(w, "  called: %s %s → %s\n", c.Method, truncate(c.URI, 60), assert.Format("wall", float64(c.WallNs)))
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
			for _, same := range r.Related {
				fmt.Fprintf(w, "         same cause: %s\n", same.Title)
			}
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
