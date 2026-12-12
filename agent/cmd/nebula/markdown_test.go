package main

import (
	"strings"
	"testing"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/assert"
	"github.com/blackmorth/nebula-php-profiler/agent/internal/profile"
)

func TestMarkdownReport(t *testing.T) {
	rules, err := assert.Parse(strings.NewReader("\"*\":\n  wall: < 100ms\n  sql.count: < 5\n"))
	if err != nil {
		t.Fatal(err)
	}
	m := measure{
		Metrics: map[string]float64{"wall": 120e6, "cpu": 80e6, "memory": 4 << 20, "sql.count": 3, "sql.time": 20e6, "loops": 1},
		Recommendations: []profile.Recommendation{{Severity: "warning", Title: "SELECT | 48 times <in a loop>",
			Related: []profile.Recommendation{{Title: "Slow query"}}}},
		HTTPStatus: 200,
		Link:       "https://nebula.example.org/#flame&request=7",
	}
	var b strings.Builder
	writeMarkdown(&b, "GET /cart", m, assert.Check(rules, "GET /cart", m.Metrics), 5, nil)
	want := "### GET /cart — **FAIL**\n\n" +
		"HTTP 200 · 120.0 ms (median of 5) · CPU 80.0 ms · memory 4.0 MB · 3 SQL queries in 20.0 ms · loops 1\n\n" +
		"| Budget | Measured | |\n|---|---|---|\n" +
		"| `wall < 100ms` | 120.0 ms | **FAIL** |\n" +
		"| `sql.count < 5` | 3 | ok |\n\n" +
		"- warning: SELECT \\| 48 times &lt;in a loop&gt;\n  - same cause: Slow query\n\n" +
		"[Profile](https://nebula.example.org/#flame&request=7)\n\n"
	if b.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", b.String(), want)
	}
}

func TestNoLinkToAnAgentOnTheRunner(t *testing.T) {
	for link, loopback := range map[string]bool{
		"http://127.0.0.1:8082/#flame": true, "http://localhost:8082/": true, "http://[::1]:8082/": true,
		"https://nebula.example.org/": false, "http://10.0.0.5:8082/": false,
	} {
		if onLoopback(link) != loopback {
			t.Errorf("%s: loopback %v", link, !loopback)
		}
	}
}
