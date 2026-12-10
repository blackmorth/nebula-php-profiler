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
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/assert"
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
		if err := json.NewEncoder(os.Stdout).Encode(jsonReport{Link: m.Link, Metrics: m.Metrics,
			Recommendations: m.Recommendations, Request: m.Summary, Results: results}); err != nil {
			fail(err)
		}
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
