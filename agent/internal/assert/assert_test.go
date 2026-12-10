package assert

import (
	"strings"
	"testing"
)

const budget = `# budgets of the shop
"GET /realisations":
  wall: < 150ms      # median
  sql.count: < 20
  http.count: 0
  memory: <= 16MB
"*":
  loops: 0
  calls[PDOStatement::execute]: <= 30
  metrics[emails.sent]: <= 1
`

func TestParseAndCheck(t *testing.T) {
	rules, err := Parse(strings.NewReader(budget))
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 7 {
		t.Fatalf("rules: %d, want 7", len(rules))
	}
	if r := rules[0]; r.Endpoint != "GET /realisations" || r.Metric != "wall" || r.Op != "<" || r.Value != 150e6 {
		t.Errorf("first rule: %+v", r)
	}
	if r := rules[5]; r.Metric != "calls[PDOStatement::execute]" || r.Op != "<=" || r.Value != 30 {
		t.Errorf("calls rule: %+v", r)
	}
	results := Check(rules, "GET /realisations", map[string]float64{
		"wall": 103e6, "sql.count": 10, "http.count": 70, "memory": 3 << 20, "loops": 1, "calls[PDOStatement::execute]": 10,
		"metrics[emails.sent]": 2,
	})
	failed := map[string]bool{}
	for _, r := range results {
		if !r.Passed {
			failed[r.Metric] = true
		}
	}
	if len(results) != 7 || !failed["http.count"] || !failed["loops"] || !failed["metrics[emails.sent]"] || len(failed) != 3 {
		t.Errorf("results: %+v", results)
	}
	if other := Check(rules, "GET /", map[string]float64{}); len(other) != 3 {
		t.Errorf("only the * rules apply to another endpoint: %+v", other)
	}
}

func TestParseErrors(t *testing.T) {
	for _, bad := range []string{
		"  wall: < 1ms\n",                 // metric outside an endpoint
		"\"GET /\":\n  speed: < 1\n",      // unknown metric
		"\"GET /\":\n  metrics[]: < 1\n",  // a counter without a name
		"\"GET /\":\n  wall: < fast\n",    // not a number
		"\"GET /\":\n  wall: < 3 hours\n", // unknown unit
	} {
		if _, err := Parse(strings.NewReader(bad)); err == nil {
			t.Errorf("no error for %q", bad)
		}
	}
}
