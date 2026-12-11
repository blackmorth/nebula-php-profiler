// nebula profiles a URL, or a scenario of several requests, from the command line and checks it against
// performance budgets, for a terminal or a CI job:
//
//	nebula curl https://staging.example.org/products
//	nebula curl --assert .nebula.yaml https://staging.example.org/products   # exit status 1 when over budget
//	nebula run --assert .nebula.yaml checkout.http                           # login, cart, payment...
//
// The request carries the trigger header; the PHP extension answers with the id of its profile
// (X-Nebula-Request), which the agent's API then serves.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/assert"
)

var version = "dev"

const usage = `Usage:
  nebula curl [options] URL     profile one request
  nebula run [options] FILE     profile the requests of a scenario (.http file), in order

curl sends a profiled request to URL, waits for its profile in the agent and prints a summary: time, SQL
queries, HTTP calls, loops, slowest functions, recommendations.

run sends the requests of a .http file (the format of the REST Client of VS Code and of JetBrains), keeping the
cookies between them, and prints a line per request. "# @capture NAME REGEXP" above a request keeps a value of
its response (a CSRF token) as {{NAME}}; "# @noprofile" sends a request without profiling it.

With --assert, both check the budgets of a .nebula.yaml file and exit with status 1 when one is exceeded.

Options:
`

type repeated []string

func (h *repeated) String() string     { return strings.Join(*h, ", ") }
func (h *repeated) Set(v string) error { *h = append(*h, v); return nil }

// common are the options of both commands.
type common struct {
	agent, key, budget string
	markdown           string
	save, baseline     string
	runs               int
	asJSON             bool
	timeout            time.Duration
}

func (c *common) register(fs *flag.FlagSet) {
	fs.StringVar(&c.agent, "agent", envOr("NEBULA_AGENT", "http://127.0.0.1:8082"), "address of the agent's interface (NEBULA_AGENT)")
	fs.StringVar(&c.key, "key", envOr("NEBULA_TRIGGER_KEY", "1"), "value of the X-Nebula-Profile header: nebula.trigger_key when set (NEBULA_TRIGGER_KEY)")
	fs.StringVar(&c.budget, "assert", "", "budget file to check, .nebula.yaml format")
	fs.IntVar(&c.runs, "n", 1, "times to send the requests; budgets apply to the median")
	fs.BoolVar(&c.asJSON, "json", false, "print the measured metrics and results as JSON")
	fs.StringVar(&c.save, "save", "", "add the measures to this file, the baseline of later runs (a build of the main branch)")
	fs.StringVar(&c.baseline, "baseline", "", "compare with the measures of this file in the Markdown report; a missing file is no baseline")
	fs.StringVar(&c.markdown, "markdown", "", "also append the report as Markdown to this file: a pull request comment, $GITHUB_STEP_SUMMARY")
	fs.DurationVar(&c.timeout, "timeout", 30*time.Second, "time to wait for a response and for its profile")
}

func (c *common) rules() []assert.Rule {
	if c.budget == "" {
		return nil
	}
	f, err := os.Open(c.budget)
	if err != nil {
		fail(err)
	}
	defer f.Close()
	rules, err := assert.Parse(f)
	if err != nil {
		fail(fmt.Errorf("%s: %w", c.budget, err))
	}
	return rules
}

// readBaseline is nil without --baseline, and empty when its file does not exist yet: the first build of a branch.
func (c *common) readBaseline() *savedMeasures {
	if c.baseline == "" {
		return nil
	}
	saved, err := readSaved(c.baseline)
	if err != nil {
		fail(fmt.Errorf("%s: %w", c.baseline, err))
	}
	return &saved
}

func (c *common) client() *client {
	return &client{agent: strings.TrimRight(c.agent, "/"), password: os.Getenv("NEBULA_UI_PASSWORD"), http: &http.Client{Timeout: c.timeout}}
}

func main() {
	if len(os.Args) >= 2 && (os.Args[1] == "-version" || os.Args[1] == "--version") {
		fmt.Println("nebula", version)
		return
	}
	if len(os.Args) < 2 || (os.Args[1] != "curl" && os.Args[1] != "run") {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	fs := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage); fs.PrintDefaults() }
	var opts common
	opts.register(fs)
	if os.Args[1] == "run" {
		runScenario(fs, &opts)
	} else {
		runCurl(fs, &opts)
	}
}

func runCurl(fs *flag.FlagSet, opts *common) {
	method := fs.String("X", "GET", "HTTP method")
	data := fs.String("d", "", "request body")
	var extra repeated
	fs.Var(&extra, "H", "extra request header, \"Name: value\" (repeatable)")
	fs.Parse(os.Args[2:])
	if fs.NArg() != 1 {
		fs.Usage()
		os.Exit(2)
	}
	extraHeaders, err := parseHeaders(extra)
	if err != nil {
		fail(err)
	}
	rules := opts.rules()
	client := opts.client()
	var measures []measure
	for i := 0; i < max(1, opts.runs); i++ {
		a, err := send(client.http, outgoing{method: *method, url: fs.Arg(0), body: *data, headers: extraHeaders}, opts.key, false)
		if err != nil {
			fail(err)
		}
		m, err := client.collect(a.profileID, opts.timeout)
		if err != nil {
			fail(err)
		}
		m.HTTPStatus = a.status
		measures = append(measures, m)
	}
	m := median(measures)
	results := assert.Check(rules, m.Summary.Endpoint, m.Metrics)

	if opts.asJSON {
		if err := json.NewEncoder(os.Stdout).Encode(reportOf(m, results)); err != nil {
			fail(err)
		}
	} else {
		printReport(os.Stdout, m, results, len(measures))
	}
	title := m.Summary.Method + " " + m.Summary.URI
	if opts.markdown != "" {
		baseline := opts.readBaseline()
		appendMarkdown(opts.markdown, func(w io.Writer) {
			writeMarkdown(w, title, m, results, len(measures), baseline)
		})
	}
	if opts.save != "" {
		save(opts.save, map[string]savedRequest{title: savedOf(m)})
	}
	exitOnFailure(results)
}

func exitOnFailure(results []assert.Result) {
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
