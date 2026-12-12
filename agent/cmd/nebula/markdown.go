// The report as Markdown, for a pull request comment or a CI job summary. Several runs can append to the same
// file, one section per request.

package main

import (
	"fmt"
	"io"
	"math"
	"net"
	"net/url"
	"os"
	"strings"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/assert"
)

func appendMarkdown(path string, write func(io.Writer)) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		fail(err)
	}
	write(f)
	if err := f.Close(); err != nil {
		fail(err)
	}
}

// writeMarkdown reports one request; with a baseline (nil without --baseline), it compares it with the base.
func writeMarkdown(w io.Writer, title string, m measure, results []assert.Result, runs int, baseline *savedMeasures) {
	verdict := "pass"
	for _, r := range results {
		if !r.Passed {
			verdict = "**FAIL**"
		}
	}
	if len(results) == 0 {
		verdict = "no budget"
	}
	var c *comparison
	if baseline != nil {
		if base, ok := baseline.Requests[title]; ok {
			compared := compare(base, m)
			c = &compared
			if v := c.verdict(); v != "" {
				verdict += " · " + v
			}
		} else {
			verdict += " · new, not measured on the base"
		}
	}
	fmt.Fprintf(w, "### %s — %s\n\n", cell(title), verdict)

	wall := assert.Format("wall", m.Metrics["wall"])
	if runs > 1 {
		wall += fmt.Sprintf(" (median of %d)", runs)
	}
	facts := []string{fmt.Sprintf("HTTP %d", m.HTTPStatus), wall, "CPU " + assert.Format("cpu", m.Metrics["cpu"]),
		"memory " + assert.Format("memory", m.Metrics["memory"])}
	for _, kind := range []string{"sql", "http", "cache", "queue", "file", "exec", "sleep"} {
		if n := m.Metrics[kind+".count"]; n > 0 {
			facts = append(facts, fmt.Sprintf("%v %s in %s", n, kindLabel[kind], assert.Format("wall", m.Metrics[kind+".time"])))
		}
	}
	for _, metric := range []string{"loops", "errors", "exceptions"} {
		if n := m.Metrics[metric]; n > 0 {
			facts = append(facts, fmt.Sprintf("%s %v", metric, n))
		}
	}
	fmt.Fprintf(w, "%s\n\n", strings.Join(facts, " · "))

	if len(results) > 0 {
		fmt.Fprintln(w, "| Budget | Measured | |\n|---|---|---|")
		for _, r := range results {
			mark := "ok"
			if !r.Passed {
				mark = "**FAIL**"
			}
			fmt.Fprintf(w, "| `%s %s` | %s | %s |\n", r.Metric, r.Text, assert.Format(r.Metric, r.Actual), mark)
		}
		fmt.Fprintln(w)
	}
	if c != nil {
		writeComparison(w, *c)
	}
	for _, r := range m.Recommendations {
		fmt.Fprintf(w, "- %s: %s\n", r.Severity, cell(r.Title))
		for _, same := range r.Related {
			fmt.Fprintf(w, "  - same cause: %s\n", cell(same.Title))
		}
	}
	if len(m.Recommendations) > 0 {
		fmt.Fprintln(w)
	}
	// The agent of a CI job is on the runner: a link to it would lead nowhere from the pull request.
	if !onLoopback(m.Link) {
		fmt.Fprintf(w, "[Profile](%s)\n\n", m.Link)
	}
}

func writeComparison(w io.Writer, c comparison) {
	fmt.Fprintln(w, "| Compared with the base | Base | Now | Change |\n|---|---|---|---|")
	for _, r := range c.Rows {
		fmt.Fprintf(w, "| `%s` | %s | %s | %s |\n", r.Name, assert.Format(r.Name, r.Base), assert.Format(r.Name, r.Now), change(r.Name, r.Base, r.Now))
	}
	fmt.Fprintln(w)
	if len(c.Functions) == 0 {
		return
	}
	fmt.Fprintln(w, "| Functions that changed most (self time) | Base | Now | Change |\n|---|---|---|---|")
	for _, r := range c.Functions {
		fmt.Fprintf(w, "| `%s` | %s | %s | %s |\n", cell(r.Name), assert.Format("wall", r.Base), assert.Format("wall", r.Now), change("wall", r.Base, r.Now))
	}
	fmt.Fprintln(w)
}

// change is a difference for counts (+2 queries) and a share for times and memory, which vary from run to run.
func change(metric string, base, now float64) string {
	if base == now {
		return "="
	}
	if !isQuantity(metric) {
		return fmt.Sprintf("%+g", now-base)
	}
	if base == 0 {
		return "new"
	}
	pct := math.Round((now/base - 1) * 100)
	if pct == 0 {
		return "="
	}
	return fmt.Sprintf("%+.0f%%", pct)
}

func isQuantity(metric string) bool {
	return metric == "wall" || metric == "cpu" || metric == "memory" || strings.HasSuffix(metric, ".time")
}

// cell keeps text from the application (titles, URLs, SQL) from breaking the Markdown around it.
func cell(s string) string {
	return strings.NewReplacer("|", `\|`, "\n", " ", "<", "&lt;", ">", "&gt;").Replace(s)
}

func onLoopback(link string) bool {
	u, err := url.Parse(link)
	if err != nil || u.Hostname() == "" {
		return true
	}
	if u.Hostname() == "localhost" {
		return true
	}
	ip := net.ParseIP(u.Hostname())
	return ip != nil && ip.IsLoopback()
}
