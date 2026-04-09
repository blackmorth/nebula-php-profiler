package main

import "unsafe"

// ── Constantes de layout (doivent correspondre à nebula_call_entry_t en C) ──
//
//   char     name[96]           = 96 bytes
//   uint64_t call_count         =  8 bytes
//   uint64_t total_wall_ns      =  8 bytes
//   uint64_t total_cpu_ns       =  8 bytes
//   uint64_t min_wall_ns        =  8 bytes
//   uint64_t max_wall_ns        =  8 bytes
//   int64_t  total_mem_delta    =  8 bytes
//   total                       = 144 bytes

const callsKeySize = 96

// CallEntry correspond octet-pour-octet à nebula_call_entry_t en C.
type CallEntry struct {
	Name          [callsKeySize]byte
	CallCount     uint64
	TotalWallNs   uint64
	TotalCpuNs    uint64
	MinWallNs     uint64
	MaxWallNs     uint64
	TotalMemDelta int64
}

const callEntrySize = int(unsafe.Sizeof(CallEntry{}))

// CallStatSnapshot est la représentation Go enrichie d'une entrée,
// avec les métriques dérivées pré-calculées pour l'API JSON.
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
