// Package scenario reads the steps nebula run sends in order: a page, a login, the pages behind it.
//
// The file is the .http format of the REST Client of VS Code and of JetBrains' HTTP client, so that a file
// written for those runs here unchanged:
//
//	@base = https://staging.example.org
//
//	### Login page
//	# @capture token name="_token" value="([^"]+)"
//	GET {{base}}/login
//
//	### Log in
//	POST {{base}}/login
//	Content-Type: application/x-www-form-urlencoded
//
//	_username=demo&_password={{$processEnv DEMO_PASSWORD}}&_token={{token}}
//
//	### Dashboard
//	GET {{base}}/dashboard
//
// Two comment directives are Nebula's own, ignored by the other tools: "# @capture NAME REGEXP" keeps the first
// group of REGEXP in the step's response as {{NAME}} for the next steps, and "# @noprofile" sends a step without
// profiling it.
package scenario

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// Scenario is the steps of a file and its variables.
type Scenario struct {
	Vars  map[string]string // "@name = value" lines, before any expansion
	Steps []Step
}

// Step is one request.
type Step struct {
	Title    string // the text after ###, if any
	Method   string
	URL      string
	Headers  []Header
	Body     string
	Captures []Capture
	Profile  bool
	Line     int // of the request line, for messages
}

// Header is one request header, as written: values may hold {{variables}}.
type Header struct {
	Name, Value string
}

// Capture keeps the first group of Pattern, matched in the step's response body, as the variable Name.
type Capture struct {
	Name    string
	Pattern *regexp.Regexp
}

var (
	variableLine = regexp.MustCompile(`^@([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*)$`)
	requestLine  = regexp.MustCompile(`^(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)\s+(\S+)(\s+HTTP/[0-9.]+)?$`)
	headerLine   = regexp.MustCompile(`^([A-Za-z0-9!#$%&'*+.^_|~-]+):\s*(.*)$`)
	captureLine  = regexp.MustCompile(`^@capture\s+([A-Za-z_][A-Za-z0-9_]*)\s+(.+)$`)
)

// Parse reads a scenario file.
func Parse(r io.Reader) (*Scenario, error) {
	sc := &Scenario{Vars: map[string]string{}}
	// Per step, what was read: nothing yet, the request line and headers, then the body after a blank line.
	const (
		before = iota
		inHeaders
		inBody
	)
	part := before
	var step Step
	var body []string
	finish := func() {
		if part != before {
			step.Body = strings.TrimRight(strings.Join(body, "\n"), "\n")
			sc.Steps = append(sc.Steps, step)
		}
		step, body, part = Step{Profile: true}, nil, before
	}
	step.Profile = true

	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for line := 1; scanner.Scan(); line++ {
		raw := strings.TrimRight(scanner.Text(), "\r")
		text := strings.TrimSpace(raw)
		if strings.HasPrefix(text, "###") {
			finish()
			step.Title = strings.TrimSpace(strings.TrimLeft(text, "#"))
			continue
		}
		if part == inBody {
			body = append(body, raw)
			continue
		}
		if comment, ok := commentText(text); ok {
			if part != before {
				continue // REST Client allows comments between headers
			}
			if comment == "@noprofile" {
				step.Profile = false
			} else if m := captureLine.FindStringSubmatch(comment); m != nil {
				pattern, err := regexp.Compile(m[2])
				if err != nil {
					return nil, fmt.Errorf("line %d: @capture %s: %w", line, m[1], err)
				}
				if pattern.NumSubexp() < 1 {
					return nil, fmt.Errorf("line %d: @capture %s: the pattern needs a group, (...), for the value", line, m[1])
				}
				step.Captures = append(step.Captures, Capture{Name: m[1], Pattern: pattern})
			} else if strings.HasPrefix(comment, "@capture") {
				return nil, fmt.Errorf("line %d: expected \"# @capture NAME REGEXP\"", line)
			}
			continue
		}
		switch part {
		case before:
			if text == "" {
				continue
			}
			if m := variableLine.FindStringSubmatch(text); m != nil {
				sc.Vars[m[1]] = strings.TrimSpace(m[2])
				continue
			}
			step.Line = line
			if m := requestLine.FindStringSubmatch(text); m != nil {
				step.Method, step.URL = m[1], m[2]
			} else if !strings.ContainsAny(text, " \t") {
				step.Method, step.URL = "GET", text // a bare URL is a GET, as in REST Client
			} else {
				return nil, fmt.Errorf("line %d: expected a request, \"METHOD URL\", got %q", line, text)
			}
			part = inHeaders
		case inHeaders:
			if text == "" {
				part = inBody
				continue
			}
			m := headerLine.FindStringSubmatch(text)
			if m == nil {
				return nil, fmt.Errorf("line %d: expected a header, \"Name: value\", or a blank line before the body, got %q", line, text)
			}
			step.Headers = append(step.Headers, Header{Name: m[1], Value: m[2]})
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	finish()
	if len(sc.Steps) == 0 {
		return nil, fmt.Errorf("no request in the file")
	}
	return sc, nil
}

// commentText is the text of a "#" or "//" comment line.
func commentText(text string) (string, bool) {
	for _, prefix := range []string{"#", "//"} {
		if strings.HasPrefix(text, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(text, prefix)), true
		}
	}
	return "", false
}

var placeholder = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)

// Expand replaces {{name}} with the variable and {{$processEnv NAME}} with the environment variable. An unknown
// name is an error rather than an empty string: a request to "/login?token=" would fail far from the cause.
func Expand(text string, vars map[string]string) (string, error) {
	var err error
	out := placeholder.ReplaceAllStringFunc(text, func(match string) string {
		name := placeholder.FindStringSubmatch(match)[1]
		if env, ok := strings.CutPrefix(name, "$processEnv "); ok {
			value, set := os.LookupEnv(strings.TrimSpace(env))
			if !set && err == nil {
				err = fmt.Errorf("environment variable %s is not set", strings.TrimSpace(env))
			}
			return value
		}
		value, ok := vars[name]
		if !ok && err == nil {
			err = fmt.Errorf("unknown variable {{%s}}", name)
		}
		return value
	})
	return out, err
}

// Variables resolves the file's variables, which may refer to the ones before them, and lets overrides
// (nebula run --var name=value) replace any of them.
func (sc *Scenario) Variables(overrides map[string]string) (map[string]string, error) {
	vars := map[string]string{}
	for name, value := range overrides {
		vars[name] = value
	}
	// The map does not keep the file's order: expand until nothing changes, as many rounds as variables.
	pending := map[string]string{}
	for name, value := range sc.Vars {
		if _, overridden := overrides[name]; !overridden {
			pending[name] = value
		}
	}
	for len(pending) > 0 {
		progressed := false
		var lastErr error
		for name, value := range pending {
			expanded, err := Expand(value, vars)
			if err != nil {
				lastErr = fmt.Errorf("@%s: %w", name, err)
				continue
			}
			vars[name] = expanded
			delete(pending, name)
			progressed = true
		}
		if !progressed {
			return nil, lastErr
		}
	}
	return vars, nil
}
