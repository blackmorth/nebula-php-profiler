// Memory that grows: across the requests a worker process serves (a leak survives each request), and within one
// request.

package profile

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

const (
	// A worker is judged from this many requests of one process, on the second half of them (see settledRequests).
	minWorkerRequests = 10
	// leakMinGrowth: below this over the requests judged, the growth may be one cache that filled.
	leakMinGrowth = 1 << 20
	// leakMinPerRequest: a slower leak takes more than ten thousand requests to fill the default memory_limit.
	leakMinPerRequest = 8 << 10
	// leakMinFit: how well a straight line explains the starting memory of the requests (Pearson's r): a leak
	// grows with every request, a cache warms up and stops.
	leakMinFit = 0.8
	// requestMinGrowth: a request whose memory climbs this much above where it started holds what it loads.
	requestMinGrowth = 32 << 20
)

// workerMemoryLeak: in a process that serves request after request (FrankenPHP worker, RoadRunner, a queue
// consumer with nebula_start()), each request starts with the memory the previous ones left.
func (f *findings) workerMemoryLeak() {
	byProcess := map[uint32][]*Request{}
	for _, r := range f.requests {
		if r.Done && r.firstMemory > 0 {
			byProcess[r.PID] = append(byProcess[r.PID], r)
		}
	}
	var worst struct {
		pid      uint32
		perReq   float64
		requests []*Request
	}
	for _, pid := range slices.Sorted(maps.Keys(byProcess)) {
		requests := byProcess[pid]
		if len(requests) < minWorkerRequests {
			continue
		}
		slices.SortFunc(requests, func(a, b *Request) int { return a.Start.Compare(b.Start) })
		requests = settledRequests(requests)
		if len(requests) < minWorkerRequests/2 {
			continue
		}
		starts := make([]float64, len(requests))
		for i, r := range requests {
			starts[i] = float64(r.firstMemory)
		}
		slope, fit := lineThrough(starts)
		if slope < leakMinPerRequest || slope*float64(len(starts)-1) < leakMinGrowth || fit < leakMinFit {
			continue
		}
		if slope > worst.perReq {
			worst.pid, worst.perReq, worst.requests = pid, slope, requests
		}
	}
	if worst.requests == nil {
		return
	}
	severity := SeverityMedium
	if worst.perReq*1000 >= 128<<20 {
		severity = SeverityHigh // 128 MB every thousand requests: the default memory_limit within hours
	}
	detail := fmt.Sprintf("Once warmed up, process %d starts each request with %s more than the one before (from %s to %s in %d requests).",
		worst.pid, fmtBytes(uint64(worst.perReq)),
		fmtBytes(worst.requests[0].firstMemory), fmtBytes(worst.requests[len(worst.requests)-1].firstMemory), len(worst.requests))
	if leads := allocators(worst.requests, 3); len(leads) > 0 {
		detail += " The code that gains the most memory while it runs: " + strings.Join(leads, ", ") + "."
	}
	title := "Memory leaks in a worker: %s more per request"
	if f.timeIn(frameSymfonyDebug) > 0 {
		// The collectors, the query log and the traceable services of debug mode keep what each request did.
		severity = SeverityLow
		title = "Memory grows in a worker in debug mode: %s more per request"
		detail = "Symfony's debug mode keeps data about each request, which may be all of it: profile with APP_DEBUG=0 to see whether the application leaks. " + detail
	}
	f.add(Recommendation{ID: "worker-memory-leak", Severity: severity,
		Title:  fmt.Sprintf(title, fmtBytes(uint64(worst.perReq))),
		Detail: detail,
		Fix: "Something kept between requests grows: a static or service property that accumulates (an array used as a cache, a logger " +
			"buffer, Doctrine's identity map). Reset it after each request: services implementing ResetInterface (kernel.reset) in " +
			"Symfony, $entityManager->clear(), Octane's flush list in Laravel. As a safety net, restart workers after a number of " +
			"requests (max_requests, --limit)."})
}

// settledRequests keeps the requests of a process, in order, that show a leak rather than a warm-up: the first visit
// of each page loads its classes and templates for good, which climbs as steadily as a leak. They are the second
// half of the longest run between two restarts of the worker, seen as its memory falling by half or more.
func settledRequests(requests []*Request) []*Request {
	longest, from := requests[:0], 0
	for i := 1; i <= len(requests); i++ {
		if i < len(requests) && requests[i].firstMemory > requests[i-1].firstMemory/2 {
			continue
		}
		if i-from > len(longest) {
			longest = requests[from:i]
		}
		from = i
	}
	return longest[len(longest)/2:]
}

// requestMemoryGrowth: a request (an import, a batch, a page that loads a whole table) whose memory climbs as it
// holds what it loads; measured at its highest sample, since the end of a request often frees it.
func (f *findings) requestMemoryGrowth() {
	var worst *Request
	for _, r := range f.requests {
		if r.highMemory < r.firstMemory+requestMinGrowth {
			continue
		}
		if worst == nil || r.highMemory-r.firstMemory > worst.highMemory-worst.firstMemory {
			worst = r
		}
	}
	if worst == nil {
		return
	}
	growth := worst.highMemory - worst.firstMemory
	detail := fmt.Sprintf("%s goes from %s to %s of memory in %s.", worst.Endpoint, fmtBytes(worst.firstMemory),
		fmtBytes(worst.highMemory), fmtMs(worst.WallNs))
	if leads := allocators([]*Request{worst}, 3); len(leads) > 0 {
		detail += " It grows most in " + strings.Join(leads, ", ") + "."
	}
	f.add(Recommendation{ID: "memory-growth", Severity: SeverityMedium,
		Title:  "Memory grows by " + fmtBytes(growth) + " during a request",
		Detail: detail + " The timeline shows when, the flame graph in Memory allocated mode where.",
		Fix: "Work in batches and let each one go: iterate (a generator, Doctrine's toIterable(), Eloquent's lazy() or chunk()) " +
			"instead of loading everything, clear() the entity manager between batches, unset() what is done with."})
}

// lineThrough fits a straight line through ys at x = 0, 1, 2…: its slope, and how well it fits (Pearson's r, 1
// for points on a rising line).
func lineThrough(ys []float64) (slope, fit float64) {
	n := float64(len(ys))
	var sumX, sumY, sumXY, sumXX, sumYY float64
	for i, y := range ys {
		x := float64(i)
		sumX, sumY, sumXY, sumXX, sumYY = sumX+x, sumY+y, sumXY+x*y, sumXX+x*x, sumYY+y*y
	}
	covariance := n*sumXY - sumX*sumY
	varianceX, varianceY := n*sumXX-sumX*sumX, n*sumYY-sumY*sumY
	if varianceX == 0 || varianceY == 0 {
		return 0, 0
	}
	return covariance / varianceX, covariance / math.Sqrt(varianceX*varianceY)
}

// allocators names the code that gained the most memory while it ran in the requests: the innermost frame of
// the application or a library (a method or a namespaced function) of each stack.
func allocators(requests []*Request, n int) []string {
	gained := map[string]uint64{}
	for _, r := range requests {
		for _, st := range r.stacks {
			if st.MemBytes == 0 {
				continue
			}
			for i := len(st.Frames) - 1; i >= 0; i-- {
				if frame := st.Frames[i]; strings.Contains(frame, "::") || strings.Contains(frame, "\\") || i == 0 {
					gained[frame] += st.MemBytes
					break
				}
			}
		}
	}
	names := slices.SortedFunc(maps.Keys(gained), func(a, b string) int { return cmp.Or(cmp.Compare(gained[b], gained[a]), cmp.Compare(a, b)) })
	var out []string
	for _, name := range names[:min(n, len(names))] {
		out = append(out, shortFrame(name)+" ("+fmtBytes(gained[name])+")")
	}
	return out
}

func fmtBytes(b uint64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(b)/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(b)/(1<<10))
	}
	return fmt.Sprintf("%d B", b)
}
