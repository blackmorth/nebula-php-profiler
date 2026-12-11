// Measures kept from one build (--save) and compared with in the next (--baseline): a pull request against its
// base branch, the way profiling services compare builds.

package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"os"
	"slices"
	"strings"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/profile"
)

// savedFunctions is how many functions, by self time, a saved request keeps: enough for the ones that matter,
// small enough for an artifact per build.
const savedFunctions = 100

// A change counts as a regression or an improvement from this share of the base and this much time: CI runners
// are noisy, and a page of 2 ms is not 50% slower for 1 ms more.
const (
	noticeableChange = 0.20
	noticeableTimeNs = 1e6
	// A function's self time moves by whole samples, 1 ms each by default, and comes from the one median request:
	// a change shows from noticeableFunctionNs and from noticeableFunctionShare of the request's time.
	noticeableFunctionNs    = 2e6
	noticeableFunctionShare = 0.05
)

type savedMeasures struct {
	Requests map[string]savedRequest `json:"requests"` // by the title of the report: "GET /cart" or a step title
}

type savedRequest struct {
	Metrics   map[string]float64 `json:"metrics"`
	Functions map[string]uint64  `json:"functions"` // self time in ns
}

func savedOf(m measure) savedRequest {
	functions := slices.Clone(m.Functions)
	slices.SortFunc(functions, func(a, b profile.Function) int { return cmp.Compare(b.SelfNs, a.SelfNs) })
	kept := map[string]uint64{}
	for _, f := range functions[:min(len(functions), savedFunctions)] {
		if f.SelfNs > 0 {
			kept[f.Name] = f.SelfNs
		}
	}
	return savedRequest{Metrics: m.Metrics, Functions: kept}
}

func readSaved(path string) (savedMeasures, error) {
	saved := savedMeasures{Requests: map[string]savedRequest{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return saved, nil
	}
	if err != nil {
		return saved, err
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		return saved, err
	}
	if saved.Requests == nil {
		saved.Requests = map[string]savedRequest{}
	}
	return saved, nil
}

// save adds the requests to the file, so that several runs of nebula in a job build one set of measures.
func save(path string, requests map[string]savedRequest) {
	saved, err := readSaved(path)
	if err != nil {
		fail(err)
	}
	maps.Copy(saved.Requests, requests)
	data, err := json.MarshalIndent(saved, "", " ")
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		fail(err)
	}
}

// comparison of one request with its baseline.
type comparison struct {
	Rows      []comparisonRow
	Functions []comparisonRow // the functions whose self time changed most
	WallRatio float64         // now / base - 1
}

type comparisonRow struct {
	Name      string
	Base, Now float64
}

// alwaysCompared are shown even unchanged; the other metrics only when they changed.
var alwaysCompared = []string{"wall", "cpu", "memory"}

func compare(base savedRequest, m measure) comparison {
	var c comparison
	for _, name := range alwaysCompared {
		c.Rows = append(c.Rows, comparisonRow{name, base.Metrics[name], m.Metrics[name]})
	}
	others := map[string]bool{}
	for name := range maps.Keys(base.Metrics) {
		others[name] = true
	}
	for name := range maps.Keys(m.Metrics) {
		others[name] = true
	}
	for _, name := range slices.Sorted(maps.Keys(others)) {
		if !slices.Contains(alwaysCompared, name) && changed(name, base.Metrics[name], m.Metrics[name]) {
			c.Rows = append(c.Rows, comparisonRow{name, base.Metrics[name], m.Metrics[name]})
		}
	}
	if base.Metrics["wall"] > 0 {
		c.WallRatio = m.Metrics["wall"]/base.Metrics["wall"] - 1
	}

	minFunctionChange := max(noticeableFunctionNs, noticeableFunctionShare*m.Metrics["wall"])
	now := savedOf(m).Functions
	var functions []comparisonRow
	names := map[string]bool{}
	for name := range maps.Keys(base.Functions) {
		names[name] = true
	}
	for name := range maps.Keys(now) {
		names[name] = true
	}
	for name := range names {
		row := comparisonRow{name, float64(base.Functions[name]), float64(now[name])}
		if changed("wall", row.Base, row.Now) && math.Abs(row.Now-row.Base) >= minFunctionChange {
			functions = append(functions, row)
		}
	}
	slices.SortFunc(functions, func(a, b comparisonRow) int {
		return cmp.Or(cmp.Compare(math.Abs(b.Now-b.Base), math.Abs(a.Now-a.Base)), strings.Compare(a.Name, b.Name))
	})
	c.Functions = functions[:min(len(functions), 5)]
	return c
}

// changed tells whether a metric moved beyond the noise: any difference of a count, a noticeable one of a time
// or of memory.
func changed(metric string, base, now float64) bool {
	switch {
	case !isQuantity(metric):
		return base != now
	case base == 0 || now == 0:
		return base != now && (metric == "memory" || math.Abs(now-base) >= noticeableTimeNs)
	case math.Abs(now/base-1) < noticeableChange:
		return false
	}
	return metric == "memory" || math.Abs(now-base) >= noticeableTimeNs
}

// verdict is "" when the wall time did not change noticeably.
func (c comparison) verdict() string {
	wall := c.Rows[0]
	if wall.Base == 0 || !changed("wall", wall.Base, wall.Now) {
		return ""
	}
	if c.WallRatio > 0 {
		return "**" + percent(c.WallRatio) + " slower** than the base"
	}
	return percent(-c.WallRatio) + " faster than the base"
}

func percent(ratio float64) string {
	return fmt.Sprintf("%.0f%%", ratio*100)
}
