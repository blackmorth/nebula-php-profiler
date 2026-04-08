package main

// CallStatSnapshot est la vue Go d'une entrée de call stats.
// Reçue via le listener UDS (MsgTypeCallStats).
type CallStatSnapshot struct {
	Name         string  `json:"name"`
	CallCount    uint64  `json:"call_count"`
	TotalWallMs  float64 `json:"total_wall_ms"`
	TotalCpuMs   float64 `json:"total_cpu_ms"`
	AvgWallMs    float64 `json:"avg_wall_ms"`
	AvgCpuMs     float64 `json:"avg_cpu_ms"`
	MinWallMs    float64 `json:"min_wall_ms"`
	MaxWallMs    float64 `json:"max_wall_ms"`
	MemDeltaKB   float64 `json:"mem_delta_kb"`
	CpuWallRatio float64 `json:"cpu_wall_ratio"`
}
