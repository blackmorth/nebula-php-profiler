// Talking to the agent: sending the profiled request, then reading its profile once it has ended.

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/profile"
)

// sendProfiled sends the request with the trigger header and returns the id of its profile.
func sendProfiled(c *http.Client, method, target, body, key string, extra headers) (string, int, error) {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, target, reader)
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("X-Nebula-Profile", key)
	req.Header.Set("User-Agent", "nebula/"+version)
	for _, h := range extra {
		name, value, ok := strings.Cut(h, ":")
		if !ok {
			return "", 0, fmt.Errorf("header %q: expected \"Name: value\"", h)
		}
		req.Header.Set(strings.TrimSpace(name), strings.TrimSpace(value))
	}
	res, err := c.Do(req)
	if err != nil {
		return "", 0, err
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	id := res.Header.Get("X-Nebula-Request")
	if id == "" {
		return "", res.StatusCode, errors.New("the response has no X-Nebula-Request header: the request was not profiled. " +
			"Is the extension loaded, and does --key match nebula.trigger_key?")
	}
	return id, res.StatusCode, nil
}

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
	Metrics         map[string]float64
	HTTPStatus      int
	Link            string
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
