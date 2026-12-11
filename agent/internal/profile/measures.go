package profile

// Measures are the metrics of one request that budgets bound (internal/assert): wall, cpu, memory,
// <kind>.count and <kind>.time, loops, errors, exceptions, metrics[name], calls[Function]. nebula curl reads them
// through the API, the agent's alerts from the store: both compute them here.
func Measures(s Summary, io IOReport, functions []Function) map[string]float64 {
	out := map[string]float64{
		"wall": float64(s.WallNs), "cpu": float64(s.CPUNs), "memory": float64(s.PeakMemory),
		"errors": float64(s.Errors), "exceptions": float64(s.Exceptions),
	}
	for _, t := range io.Totals {
		out[t.Kind+".count"] = float64(t.Count)
		out[t.Kind+".time"] = float64(t.TotalNs)
	}
	loops := 0
	for _, g := range io.Groups {
		if g.Repeated {
			loops++
		}
	}
	out["loops"] = float64(loops)
	for name, value := range s.Metrics {
		out["metrics["+name+"]"] = float64(value)
	}
	for _, f := range functions {
		if f.Calls > 0 {
			out["calls["+f.Name+"]"] = float64(f.Calls)
		}
	}
	return out
}

// RequestMeasures reads the measures of one request from the store; false when it is not kept.
func (s *Store) RequestMeasures(id uint64) (Summary, map[string]float64, bool) {
	summary, metrics, _, ok := s.requestMeasures(id)
	return summary, metrics, ok
}

func (s *Store) requestMeasures(id uint64) (Summary, map[string]float64, []Function, bool) {
	summary, ok := s.Request(id)
	if !ok {
		return Summary{}, nil, nil, false
	}
	sel := Selector{IDs: []uint64{id}}
	functions := s.Functions(sel)
	return summary, Measures(summary, s.IO(sel), functions), functions, true
}
