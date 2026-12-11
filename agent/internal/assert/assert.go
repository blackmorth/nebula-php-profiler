// Package assert reads performance budgets (.nebula.yaml) and checks the metrics of a profiled request against
// them, for nebula curl in a CI job.
//
// The file is a small subset of YAML: endpoints as keys, metrics with a bound below them.
//
//	"GET /realisations":
//	  wall: < 150ms
//	  sql.count: < 20
//	  http.count: 0
//	"*":                # every endpoint
//	  loops: 0
//	  errors: 0         # PHP warnings, notices, deprecations; exceptions: throws
//	  calls[PDOStatement::execute]: <= 30
//	  metrics[emails.sent]: <= 1   # a counter of nebula_count(), 0 when not counted
package assert

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// Rule is one bound: Metric Op Value, Value in the metric's base unit (nanoseconds, bytes, a count).
type Rule struct {
	Endpoint string // "GET /path", or "*" for every endpoint
	Metric   string
	Op       string // <, <=, >, >=, ==
	Value    float64
	Text     string // the bound as written, for messages
	Line     int
}

// Parse reads a budget file.
func Parse(r io.Reader) ([]Rule, error) {
	var rules []Rule
	endpoint := ""
	scanner := bufio.NewScanner(r)
	for line := 1; scanner.Scan(); line++ {
		raw := scanner.Text()
		if i := strings.Index(raw, " #"); i >= 0 {
			raw = raw[:i]
		}
		if strings.HasPrefix(strings.TrimSpace(raw), "#") || strings.TrimSpace(raw) == "" {
			continue
		}
		indented := raw[0] == ' ' || raw[0] == '\t'
		text := strings.TrimSpace(raw)
		key, value, ok := cutKey(text)
		if !ok {
			return nil, fmt.Errorf("line %d: expected \"key: value\", got %q", line, text)
		}
		if !indented {
			if value != "" {
				return nil, fmt.Errorf("line %d: an endpoint (%q) takes its metrics on the lines below", line, key)
			}
			endpoint = unquote(key)
			continue
		}
		if endpoint == "" {
			return nil, fmt.Errorf("line %d: metric %q outside an endpoint", line, key)
		}
		metric := unquote(key)
		if err := checkMetric(metric); err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		op, number, err := parseBound(value)
		if err != nil {
			return nil, fmt.Errorf("line %d: %s: %w", line, metric, err)
		}
		rules = append(rules, Rule{Endpoint: endpoint, Metric: metric, Op: op, Value: number, Text: value, Line: line})
	}
	return rules, scanner.Err()
}

// cutKey splits "key: value" at the first colon followed by a space or the end, so that a key may hold "::"
// (calls[PDOStatement::execute]).
func cutKey(text string) (string, string, bool) {
	for i := 0; i < len(text); i++ {
		if text[i] != ':' {
			continue
		}
		if i == len(text)-1 {
			return strings.TrimSpace(text[:i]), "", true
		}
		if text[i+1] == ' ' || text[i+1] == '\t' {
			return strings.TrimSpace(text[:i]), strings.TrimSpace(text[i+1:]), true
		}
	}
	return "", "", false
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		return s[1 : len(s)-1]
	}
	return s
}

// Metrics lists the metric names a budget may use, with their unit.
var Metrics = map[string]string{
	"wall": "time", "cpu": "time", "memory": "bytes", "loops": "count",
	"sql.count": "count", "sql.time": "time", "http.count": "count", "http.time": "time",
	"cache.count": "count", "cache.time": "time", "file.count": "count", "file.time": "time",
	"queue.count": "count", "queue.time": "time", "exec.count": "count", "exec.time": "time",
	"sleep.count": "count", "sleep.time": "time", "errors": "count", "exceptions": "count",
}

func checkMetric(metric string) error {
	for _, family := range []string{"calls[", "metrics["} {
		if strings.HasPrefix(metric, family) && strings.HasSuffix(metric, "]") && len(metric) > len(family)+1 {
			return nil
		}
	}
	if _, ok := Metrics[metric]; !ok {
		return fmt.Errorf("unknown metric %q", metric)
	}
	return nil
}

var units = map[string]float64{
	"ns": 1, "us": 1e3, "µs": 1e3, "ms": 1e6, "s": 1e9,
	"b": 1, "kb": 1024, "k": 1024, "mb": 1 << 20, "m": 1 << 20, "gb": 1 << 30, "g": 1 << 30,
}

func parseBound(text string) (string, float64, error) {
	op := "=="
	for _, candidate := range []string{"<=", ">=", "==", "<", ">", "="} {
		if strings.HasPrefix(text, candidate) {
			op = candidate
			text = strings.TrimSpace(text[len(candidate):])
			break
		}
	}
	if op == "=" {
		op = "=="
	}
	text = strings.ToLower(strings.ReplaceAll(text, " ", ""))
	i := 0
	for i < len(text) && (text[i] >= '0' && text[i] <= '9' || text[i] == '.') {
		i++
	}
	number, err := strconv.ParseFloat(text[:i], 64)
	if err != nil {
		return "", 0, fmt.Errorf("expected a number, got %q", text)
	}
	if unit := text[i:]; unit != "" {
		factor, ok := units[unit]
		if !ok {
			return "", 0, fmt.Errorf("unknown unit %q", unit)
		}
		number *= factor
	}
	return op, number, nil
}

// Result is a rule checked against a measured value.
type Result struct {
	Rule
	Actual float64
	Passed bool
}

// Check applies the rules that concern endpoint to the measured metrics. A metric the request did not report
// counts as 0 (no SQL event: sql.count is 0).
func Check(rules []Rule, endpoint string, metrics map[string]float64) []Result {
	var out []Result
	for _, r := range rules {
		if r.Endpoint != "*" && r.Endpoint != endpoint {
			continue
		}
		actual := metrics[r.Metric]
		out = append(out, Result{Rule: r, Actual: actual, Passed: compare(actual, r.Op, r.Value)})
	}
	return out
}

func compare(actual float64, op string, bound float64) bool {
	switch op {
	case "<":
		return actual < bound
	case "<=":
		return actual <= bound
	case ">":
		return actual > bound
	case ">=":
		return actual >= bound
	default:
		return math.Abs(actual-bound) < 1e-9
	}
}

// Format shows a value in the unit of its metric.
func Format(metric string, v float64) string {
	switch Metrics[metric] {
	case "time":
		switch {
		case v >= 1e9:
			return strconv.FormatFloat(v/1e9, 'f', 2, 64) + " s"
		case v >= 1e6:
			return strconv.FormatFloat(v/1e6, 'f', 1, 64) + " ms"
		default:
			return strconv.FormatFloat(v/1e3, 'f', 0, 64) + " µs"
		}
	case "bytes":
		switch {
		case v >= 1<<20:
			return strconv.FormatFloat(v/(1<<20), 'f', 1, 64) + " MB"
		case v >= 1024:
			return strconv.FormatFloat(v/1024, 'f', 1, 64) + " KB"
		default:
			return strconv.FormatFloat(v, 'f', 0, 64) + " B"
		}
	default:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
}
