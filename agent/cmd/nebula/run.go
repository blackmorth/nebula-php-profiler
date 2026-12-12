// nebula run: the requests of a scenario file in order, each profiled unless marked otherwise.

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"strings"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/assert"
	"github.com/blackmorth/nebula-php-profiler/agent/internal/scenario"
)

// stepRun is a step's outcome over the runs: its measures when it is profiled, the median one, and the budgets.
type stepRun struct {
	step     scenario.Step
	status   int
	measures []measure
	median   measure
	results  []assert.Result
}

// scenarioReport is what --json prints for a scenario: a report per profiled step, in order.
type scenarioReport struct {
	Steps []scenarioStepReport `json:"steps"`
}

type scenarioStepReport struct {
	Title string `json:"title"`
	jsonReport
}

func runScenario(fs *flag.FlagSet, opts *common) {
	var vars repeated
	fs.Var(&vars, "var", "set a variable of the file, name=value (repeatable): another host than the file's")
	fs.Parse(os.Args[2:])
	if fs.NArg() != 1 {
		fs.Usage()
		os.Exit(2)
	}
	file, err := os.Open(fs.Arg(0))
	if err != nil {
		fail(err)
	}
	sc, err := scenario.Parse(file)
	file.Close()
	if err != nil {
		fail(fmt.Errorf("%s: %w", fs.Arg(0), err))
	}
	overrides := map[string]string{}
	for _, v := range vars {
		name, value, ok := strings.Cut(v, "=")
		if !ok {
			fail(fmt.Errorf("--var %q: expected name=value", v))
		}
		overrides[name] = value
	}
	rules := opts.rules()
	agent := opts.client()

	steps := make([]stepRun, len(sc.Steps))
	for i := range steps {
		steps[i].step = sc.Steps[i]
	}
	for run := 0; run < max(1, opts.runs); run++ {
		if err := runOnce(sc, overrides, steps, agent, opts); err != nil {
			fail(err)
		}
	}
	var failed []assert.Result
	for i := range steps {
		s := &steps[i]
		if len(s.measures) == 0 {
			continue
		}
		s.median = median(s.measures)
		s.results = assert.Check(rules, s.median.Summary.Endpoint, s.median.Metrics)
		failed = append(failed, s.results...)
	}

	if opts.asJSON {
		report := scenarioReport{Steps: []scenarioStepReport{}}
		for _, s := range steps {
			if len(s.measures) > 0 {
				report.Steps = append(report.Steps, scenarioStepReport{Title: s.step.Title, jsonReport: reportOf(s.median, s.results)})
			}
		}
		if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
			fail(err)
		}
	} else {
		printScenario(os.Stdout, steps, max(1, opts.runs))
	}
	if opts.markdown != "" {
		baseline := opts.readBaseline()
		appendMarkdown(opts.markdown, func(w io.Writer) {
			for _, s := range steps {
				if len(s.measures) > 0 {
					writeMarkdown(w, stepLabel(s.step), s.median, s.results, max(1, opts.runs), baseline)
				}
			}
		})
	}
	if opts.save != "" {
		saved := map[string]savedRequest{}
		for _, s := range steps {
			if len(s.measures) > 0 {
				saved[stepLabel(s.step)] = savedOf(s.median)
			}
		}
		save(opts.save, saved)
	}
	exitOnFailure(failed)
}

func stepLabel(step scenario.Step) string {
	if step.Title != "" {
		return step.Title
	}
	return step.Method + " " + step.URL
}

// runOnce sends every step once. Each run starts without cookies, as a new visitor, and redirects are not
// followed: a step is one request, and the scenario says where to go next.
func runOnce(sc *scenario.Scenario, overrides map[string]string, steps []stepRun, agent *client, opts *common) error {
	vars, err := sc.Variables(overrides)
	if err != nil {
		return err
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return err
	}
	site := &http.Client{Timeout: opts.timeout, Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for i := range steps {
		s := &steps[i]
		o, err := outgoingOf(s.step, vars)
		if err != nil {
			return fmt.Errorf("line %d: %w", s.step.Line, err)
		}
		key := ""
		if s.step.Profile {
			key = opts.key
		}
		a, err := send(site, o, key, len(s.step.Captures) > 0)
		if err != nil {
			return fmt.Errorf("line %d: %s %s: %w", s.step.Line, o.method, o.url, err)
		}
		s.status = a.status
		for _, c := range s.step.Captures {
			m := c.Pattern.FindSubmatch(a.body)
			if m == nil {
				return fmt.Errorf("line %d: @capture %s: %s not found in the response (%d)", s.step.Line, c.Name, c.Pattern, a.status)
			}
			vars[c.Name] = string(m[1])
		}
		if s.step.Profile {
			m, err := agent.collect(a.profileID, opts.timeout)
			if err != nil {
				return err
			}
			m.HTTPStatus = a.status
			s.measures = append(s.measures, m)
		}
	}
	return nil
}

func outgoingOf(step scenario.Step, vars map[string]string) (outgoing, error) {
	o := outgoing{method: step.Method}
	var err error
	if o.url, err = scenario.Expand(step.URL, vars); err != nil {
		return o, err
	}
	if o.body, err = scenario.Expand(step.Body, vars); err != nil {
		return o, err
	}
	for _, h := range step.Headers {
		value, err := scenario.Expand(h.Value, vars)
		if err != nil {
			return o, err
		}
		o.headers = append(o.headers, header{h.Name, value})
	}
	return o, nil
}

// printScenario prints a line per step, then what each profiled step found: loops, recommendations, budgets.
func printScenario(w io.Writer, steps []stepRun, runs int) {
	if runs > 1 {
		fmt.Fprintf(w, "Median of %d runs\n", runs)
	}
	for i, s := range steps {
		label := stepLabel(s.step)
		if len(s.measures) == 0 {
			fmt.Fprintf(w, "%2d. %-40s → %d  (not profiled)\n", i+1, truncate(label, 40), s.status)
			continue
		}
		m := s.median
		line := fmt.Sprintf("%2d. %-40s → %d  %9s", i+1, truncate(label, 40), m.HTTPStatus, assert.Format("wall", m.Metrics["wall"]))
		for _, kind := range []string{"sql", "http", "cache", "queue", "file", "exec", "sleep"} {
			if n := m.Metrics[kind+".count"]; n > 0 {
				line += fmt.Sprintf("  %s %v", kind, n)
			}
		}
		if loops := m.Metrics["loops"]; loops > 0 {
			line += fmt.Sprintf("  loops %v", loops)
		}
		fmt.Fprintln(w, line)
	}
	for i, s := range steps {
		if len(s.measures) == 0 || (len(s.median.Recommendations) == 0 && len(s.results) == 0) {
			continue
		}
		fmt.Fprintf(w, "\n%d. %s %s\n", i+1, s.median.Summary.Method, s.median.Summary.URI)
		for _, r := range s.median.Recommendations {
			fmt.Fprintf(w, "  [%s] %s\n", r.Severity, r.Title)
			for _, same := range r.Related {
				fmt.Fprintf(w, "    same cause: %s\n", same.Title)
			}
		}
		for _, r := range s.results {
			mark := "ok  "
			if !r.Passed {
				mark = "FAIL"
			}
			fmt.Fprintf(w, "  %s %s %s (measured %s)\n", mark, r.Metric, r.Text, assert.Format(r.Metric, r.Actual))
		}
		fmt.Fprintf(w, "  Profile: %s\n", s.median.Link)
	}
}
