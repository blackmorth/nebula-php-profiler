// Trends read the history: an endpoint over a period against the period before, and its course hour by hour.

package profile

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"time"
)

// TrendSummary describes the requests of an endpoint over a span of time.
type TrendSummary struct {
	Requests       uint64  `json:"requests"`
	MedianNs       uint64  `json:"median_ns"`
	P95Ns          uint64  `json:"p95_ns"`
	AvgCPUNs       uint64  `json:"avg_cpu_ns"`
	PeakMemory     uint64  `json:"peak_memory"`
	SQLPerRequest  float64 `json:"sql_per_request"`
	HTTPPerRequest float64 `json:"http_per_request"`
	Errors         uint64  `json:"errors"`
	Exceptions     uint64  `json:"exceptions"`
	Fatal          uint64  `json:"fatal"`
}

func trendSummaryOf(h *HourStats) TrendSummary {
	if h.Requests == 0 {
		return TrendSummary{}
	}
	n := float64(h.Requests)
	return TrendSummary{Requests: h.Requests, MedianNs: h.Percentile(0.5), P95Ns: h.Percentile(0.95),
		AvgCPUNs: h.CPUNs / h.Requests, PeakMemory: h.PeakMemory,
		SQLPerRequest: float64(h.SQLCount) / n, HTTPPerRequest: float64(h.HTTPCount) / n,
		Errors: h.Errors, Exceptions: h.Exceptions, Fatal: h.Fatal}
}

// EndpointTrend compares an endpoint over a period with the period before.
type EndpointTrend struct {
	Endpoint string       `json:"endpoint"`
	Site     string       `json:"site,omitempty"`
	Now      TrendSummary `json:"now"`
	Before   TrendSummary `json:"before"`
	// ChangePct is the change of the median wall time; absent when one of the periods has no request.
	ChangePct *int `json:"change_pct,omitempty"`
	// Medians are the median wall times over the period in trendSlices slices, oldest first, 0 without request.
	Medians []uint64 `json:"medians"`
}

const trendSlices = 24

// window is a span of whole hours, [first, last].
type window struct{ first, last int64 }

func periodWindows(now time.Time, period time.Duration) (current, before window) {
	hours := max(int64(period/time.Hour), 1)
	last := now.Unix() / 3600
	current = window{last - hours + 1, last}
	return current, window{current.first - hours, current.first - 1}
}

// sum adds up the hours of an endpoint in a window.
func (h *History) sum(endpoint string, w window) *HourStats {
	total := &HourStats{}
	for hour := w.first; hour <= w.last; hour++ {
		if stats := h.hours[hour][endpoint]; stats != nil {
			total.add(stats)
		}
	}
	return total
}

// Endpoints lists the endpoints with requests in the period ending now, the most requested first.
func (h *History) Endpoints(now time.Time, period time.Duration) []EndpointTrend {
	current, before := periodWindows(now, period)
	h.mu.Lock()
	defer h.mu.Unlock()
	names := map[string]bool{}
	for hour := current.first; hour <= current.last; hour++ {
		for name := range maps.Keys(h.hours[hour]) {
			names[name] = true
		}
	}
	out := []EndpointTrend{}
	for name := range names {
		ep := siteEndpointOf(name)
		t := EndpointTrend{Endpoint: ep.endpoint, Site: ep.site, Now: trendSummaryOf(h.sum(name, current)), Before: trendSummaryOf(h.sum(name, before))}
		if t.Now.MedianNs > 0 && t.Before.MedianNs > 0 {
			change := int((float64(t.Now.MedianNs)/float64(t.Before.MedianNs) - 1) * 100)
			t.ChangePct = &change
		}
		span := current.last - current.first + 1
		for i := range int64(trendSlices) {
			slice := window{current.first + span*i/trendSlices, current.first + span*(i+1)/trendSlices - 1}
			if slice.last < slice.first {
				continue // a period shorter than trendSlices hours
			}
			t.Medians = append(t.Medians, h.sum(name, slice).Percentile(0.5))
		}
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b EndpointTrend) int {
		return cmp.Or(cmp.Compare(b.Now.Requests, a.Now.Requests), cmp.Compare(a.Endpoint, b.Endpoint), cmp.Compare(a.Site, b.Site))
	})
	return out
}

// TrendPoint is a step of an endpoint's course.
type TrendPoint struct {
	Start time.Time `json:"start"`
	TrendSummary
}

// FunctionTrend is the self time a function takes per request of an endpoint, over the period and the one before.
type FunctionTrend struct {
	Name     string  `json:"name"`
	NowNs    float64 `json:"now_ns"`
	BeforeNs float64 `json:"before_ns"`
}

// EndpointCourse is an endpoint over a period: its steps, and the functions whose self time changed most against
// the period before.
type EndpointCourse struct {
	Endpoint  string          `json:"endpoint"`
	Site      string          `json:"site,omitempty"`
	StepHours int64           `json:"step_hours"`
	Points    []TrendPoint    `json:"points"`
	Functions []FunctionTrend `json:"functions"`
}

// maxCoursePoints keeps a month readable: hours up to a week, then steps of several hours.
const maxCoursePoints = 168

const shownFunctionTrends = 10

func (h *History) Course(site, endpoint string, now time.Time, period time.Duration) EndpointCourse {
	current, before := periodWindows(now, period)
	span := current.last - current.first + 1
	step := (span + maxCoursePoints - 1) / maxCoursePoints
	course := EndpointCourse{Endpoint: endpoint, Site: site, StepHours: step, Points: []TrendPoint{}, Functions: []FunctionTrend{}}
	key := siteEndpoint{site: site, endpoint: endpoint}.historyKey()
	h.mu.Lock()
	defer h.mu.Unlock()
	for first := current.first; first <= current.last; first += step {
		stats := h.sum(key, window{first, min(first+step-1, current.last)})
		course.Points = append(course.Points, TrendPoint{Start: time.Unix(first*3600, 0).UTC(), TrendSummary: trendSummaryOf(stats)})
	}

	// Self times are kept by day: the window widens to the days it touches, requests included.
	perRequest := func(w window) map[string]float64 {
		firstDay, lastDay := w.first/24, w.last/24
		out := map[string]float64{}
		requests := h.sum(key, window{firstDay * 24, lastDay*24 + 23}).Requests
		if requests == 0 {
			return out
		}
		for day := firstDay; day <= lastDay; day++ {
			for name, ns := range h.days[day][key] {
				out[name] += float64(ns) / float64(requests)
			}
		}
		return out
	}
	nowTimes, beforeTimes := perRequest(current), perRequest(before)
	names := map[string]bool{}
	for name := range maps.Keys(nowTimes) {
		names[name] = true
	}
	for name := range maps.Keys(beforeTimes) {
		names[name] = true
	}
	for name := range names {
		course.Functions = append(course.Functions, FunctionTrend{Name: name, NowNs: nowTimes[name], BeforeNs: beforeTimes[name]})
	}
	// With no period before to compare with, the heaviest functions; otherwise those that changed most.
	slices.SortFunc(course.Functions, func(a, b FunctionTrend) int {
		return cmp.Or(cmp.Compare(math.Abs(b.NowNs-b.BeforeNs), math.Abs(a.NowNs-a.BeforeNs)), cmp.Compare(a.Name, b.Name))
	})
	course.Functions = course.Functions[:min(len(course.Functions), shownFunctionTrends)]
	return course
}
