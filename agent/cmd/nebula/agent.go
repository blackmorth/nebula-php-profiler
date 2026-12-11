// Talking to the agent: sending the profiled request, then reading its profile once it has ended.

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/profile"
)

// outgoing is one request to the profiled site.
type outgoing struct {
	method, url, body string
	headers           []header
}

type header struct{ name, value string }

// parseHeaders reads the "Name: value" options of -H.
func parseHeaders(raw []string) ([]header, error) {
	var out []header
	for _, h := range raw {
		name, value, ok := strings.Cut(h, ":")
		if !ok {
			return nil, fmt.Errorf("header %q: expected \"Name: value\"", h)
		}
		out = append(out, header{strings.TrimSpace(name), strings.TrimSpace(value)})
	}
	return out, nil
}

// answer is what the site replied: the status, the body when asked for, and the id of the profile when the
// request was profiled.
type answer struct {
	status    int
	body      []byte
	profileID string
}

// send sends the request, with the trigger header when key is not empty, and reads the answer.
func send(c *http.Client, o outgoing, key string, keepBody bool) (answer, error) {
	var reader io.Reader
	if o.body != "" {
		reader = strings.NewReader(o.body)
	}
	req, err := http.NewRequest(o.method, o.url, reader)
	if err != nil {
		return answer{}, err
	}
	if key != "" {
		req.Header.Set("X-Nebula-Profile", key)
	}
	req.Header.Set("User-Agent", "nebula/"+version)
	for _, h := range o.headers {
		if strings.EqualFold(h.name, "Host") {
			req.Host = h.value // Go sends req.Host and ignores a Host header: an IP and the site's name behind it
			continue
		}
		req.Header.Set(h.name, h.value)
	}
	res, err := c.Do(req)
	if err != nil {
		return answer{}, err
	}
	defer res.Body.Close()
	a := answer{status: res.StatusCode, profileID: res.Header.Get("X-Nebula-Request")}
	if keepBody {
		a.body, err = io.ReadAll(io.LimitReader(res.Body, 32<<20))
	} else {
		_, err = io.Copy(io.Discard, res.Body)
	}
	if err != nil {
		return a, err
	}
	if key != "" && a.profileID == "" {
		return a, errNotProfiled
	}
	return a, nil
}

var errNotProfiled = errors.New("the response has no X-Nebula-Request header: the request was not profiled. " +
	"Is the extension loaded, and does --key match nebula.trigger_key?")

type client struct {
	agent    string
	password string
	http     *http.Client
}

func (c *client) get(path string, into any) error {
	req, err := http.NewRequest(http.MethodGet, c.agent+path, nil)
	if err != nil {
		return err
	}
	if c.password != "" {
		req.SetBasicAuth("nebula", c.password)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("agent: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("agent: GET %s: %s", path, res.Status)
	}
	return json.NewDecoder(res.Body).Decode(into)
}

type measure struct {
	Summary         profile.Summary
	IO              profile.IOReport
	Functions       []profile.Function
	Recommendations []profile.Recommendation
	// Called are the profiles of the services the request called with nebula_propagation_headers().
	Called     []profile.Summary
	Metrics    map[string]float64
	HTTPStatus int
	Link       string
}

// collect waits until the agent holds the finished profile, then reads it.
func (c *client) collect(id string, timeout time.Duration) (measure, error) {
	var m measure
	deadline := time.Now().Add(timeout)
	for {
		err := c.get("/api/requests/"+id, &m.Summary)
		if err == nil && m.Summary.Done {
			break
		}
		if time.Now().After(deadline) {
			if err == nil {
				err = errors.New("the profile did not end in time")
			}
			return m, fmt.Errorf("request %s: %w", id, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	q := "?requests=" + url.QueryEscape(id)
	if err := c.get("/api/io"+q, &m.IO); err != nil {
		return m, err
	}
	if err := c.get("/api/functions"+q, &m.Functions); err != nil {
		return m, err
	}
	if err := c.get("/api/recommendations"+q, &m.Recommendations); err != nil {
		return m, err
	}
	var recent []profile.Summary
	if err := c.get("/api/requests?limit=500", &recent); err != nil {
		return m, err
	}
	for _, r := range recent {
		if r.Parent == id {
			m.Called = append(m.Called, r)
		}
	}
	slices.SortFunc(m.Called, func(a, b profile.Summary) int { return a.Start.Compare(b.Start) })
	m.Link = c.agent + "/#flame&request=" + id
	m.Metrics = metricsOf(m)
	return m, nil
}

func metricsOf(m measure) map[string]float64 {
	out := map[string]float64{
		"wall": float64(m.Summary.WallNs), "cpu": float64(m.Summary.CPUNs), "memory": float64(m.Summary.PeakMemory),
	}
	for _, t := range m.IO.Totals {
		out[t.Kind+".count"] = float64(t.Count)
		out[t.Kind+".time"] = float64(t.TotalNs)
	}
	loops := 0
	for _, g := range m.IO.Groups {
		if g.Repeated {
			loops++
		}
	}
	out["loops"] = float64(loops)
	out["errors"] = float64(m.Summary.Errors)
	out["exceptions"] = float64(m.Summary.Exceptions)
	for name, value := range m.Summary.Metrics {
		out["metrics["+name+"]"] = float64(value)
	}
	for _, f := range m.Functions {
		if f.Calls > 0 {
			out["calls["+f.Name+"]"] = float64(f.Calls)
		}
	}
	return out
}

// median keeps the run whose wall time is the median: its other metrics stay consistent with each other.
func median(ms []measure) measure {
	sorted := append([]measure(nil), ms...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Summary.WallNs < sorted[j].Summary.WallNs })
	return sorted[len(sorted)/2]
}
