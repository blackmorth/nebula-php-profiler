// The report as Markdown, for a pull request comment or a CI job summary. Several runs can append to the same
// file, one section per request.

package main

import (
	"fmt"
	"io"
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

func writeMarkdown(w io.Writer, title string, m measure, results []assert.Result, runs int) {
	verdict := "pass"
	for _, r := range results {
		if !r.Passed {
			verdict = "**FAIL**"
		}
	}
	if len(results) == 0 {
		verdict = "no budget"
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
	for _, r := range m.Recommendations {
		fmt.Fprintf(w, "- %s: %s\n", r.Severity, cell(r.Title))
	}
	if len(m.Recommendations) > 0 {
		fmt.Fprintln(w)
	}
	// The agent of a CI job is on the runner: a link to it would lead nowhere from the pull request.
	if !onLoopback(m.Link) {
		fmt.Fprintf(w, "[Profile](%s)\n\n", m.Link)
	}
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
