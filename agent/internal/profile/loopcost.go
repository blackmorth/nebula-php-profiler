// What a loop costs: the query or the HTTP call is only a part of it. Around each one the ORM builds its objects, the
// storage client signs its request: work that goes away with the loop.

package profile

import "slices"

// call is a function calling another.
type call struct{ caller, callee string }

// callOutOf is the call through which stack (innermost first) leaves origin, the application's code: the function
// of a library. It is empty when origin makes the I/O itself.
func callOutOf(stack []string, origin string) call {
	if i := slices.Index(stack, origin); i > 0 {
		return call{caller: origin, callee: stack[i-1]}
	}
	return call{}
}

// loopCost is the time the calls of a loop take with the library code around them. The samples give the time of
// the call out of the application; the statements that go through that same call share it by their own times.
func (f *findings) loopCost(g IOGroup) uint64 {
	if g.loopCall == (call{}) {
		return g.TotalNs
	}
	var sampled, inEvents uint64
	for _, r := range f.requests {
		for _, st := range r.stacks {
			if hasCall(st.Frames, g.loopCall) {
				sampled += st.Ticks * r.IntervalNs
			}
		}
		inEvents += r.eventTimeIn(g.loopCall)
	}
	if inEvents == 0 {
		return g.TotalNs
	}
	return max(g.TotalNs, uint64(float64(sampled)*min(float64(g.TotalNs)/float64(inEvents), 1)))
}

// hasCall tells whether a stack, root first, contains the call.
func hasCall(frames []string, c call) bool {
	for i := 1; i < len(frames); i++ {
		if frames[i] == c.callee && frames[i-1] == c.caller {
			return true
		}
	}
	return false
}

// eventTimeIn sums the events of the request made through the call.
func (r *Request) eventTimeIn(c call) uint64 {
	var total uint64
	for _, e := range r.events {
		for i := 1; i < len(e.Frames); i++ { // innermost first
			if r.frames[e.Frames[i]] == c.caller && r.frames[e.Frames[i-1]] == c.callee {
				total += e.DurationNs
				break
			}
		}
	}
	return total
}
