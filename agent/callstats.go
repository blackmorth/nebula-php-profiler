package main

import (
	"fmt"
	"sync/atomic"
	"unsafe"

	"os"

	"golang.org/x/sys/unix"
)

/*
 * Layout de nebula_calls_shm_t (doit correspondre au C) :
 *   [0..7]   seq_write   uint64
 *   [8..15]  seq_commit  uint64
 *   [16..23] request_id  uint64
 *   [24..31] entry_count uint64
 *   [32..]   entries[4096] × CallEntry (200 bytes chacun)
 *
 * CallEntry :
 *   name[96]          string (NUL-terminated)
 *   call_count        uint64
 *   total_wall_ns     uint64
 *   total_cpu_ns      uint64
 *   min_wall_ns       uint64
 *   max_wall_ns       uint64
 *   total_mem_delta   int64
 *   total = 96 + 6×8 = 144 bytes
 */

const (
	callsKeySize    = 96
	callsMaxEntries = 4096
	callsHeaderSize = 32

	offSeqWrite   = 0
	offSeqCommit  = 8
	offCallReqID  = 16
	offEntryCount = 24
)

// CallEntry correspond à nebula_call_entry_t.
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

// CallStatsShm lit le second shm /nebula_calls.
type CallStatsShm struct {
	mem     []byte
	lastSeq uint64
}

func OpenCallStatsShm(path string) (*CallStatsShm, error) {
	size := callsHeaderSize + callsMaxEntries*callEntrySize

	fd, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, fmt.Errorf("callstats shm open: %w", err)
	}
	defer fd.Close()

	info, err := fd.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() != int64(size) {
		if err := fd.Truncate(int64(size)); err != nil {
			return nil, err
		}
	}

	mem, err := unix.Mmap(int(fd.Fd()), 0, size,
		unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		return nil, fmt.Errorf("callstats mmap: %w", err)
	}

	return &CallStatsShm{mem: mem}, nil
}

func (c *CallStatsShm) load64(offset int) uint64 {
	return atomic.LoadUint64((*uint64)(unsafe.Pointer(&c.mem[offset])))
}

// CallStatSnapshot est la vue Go d'une entrée de call stats.
type CallStatSnapshot struct {
	Name        string  `json:"name"`
	CallCount   uint64  `json:"call_count"`
	TotalWallMs float64 `json:"total_wall_ms"`
	TotalCpuMs  float64 `json:"total_cpu_ms"`
	AvgWallMs   float64 `json:"avg_wall_ms"`
	AvgCpuMs    float64 `json:"avg_cpu_ms"`
	MinWallMs   float64 `json:"min_wall_ms"`
	MaxWallMs   float64 `json:"max_wall_ms"`
	MemDeltaKB  float64 `json:"mem_delta_kb"`
	// Ratio CPU/Wall : proche de 1 = CPU-bound, proche de 0 = I/O-bound
	CpuWallRatio float64 `json:"cpu_wall_ratio"`
}

// ReadIfNew lit les call stats si une nouvelle requête a été flushée.
// Retourne nil si rien de nouveau depuis le dernier appel.
func (c *CallStatsShm) ReadIfNew() (uint64, []CallStatSnapshot) {
	seqCommit := c.load64(offSeqCommit)
	seqWrite := c.load64(offSeqWrite)

	// Écriture en cours (seq_write != seq_commit) → attendre
	if seqWrite != seqCommit {
		return 0, nil
	}
	// Pas de nouvelles données
	if seqCommit == c.lastSeq {
		return 0, nil
	}
	c.lastSeq = seqCommit

	requestID := c.load64(offCallReqID)
	entryCount := c.load64(offEntryCount)
	if entryCount > callsMaxEntries {
		entryCount = callsMaxEntries
	}

	out := make([]CallStatSnapshot, 0, entryCount)
	for i := uint64(0); i < entryCount; i++ {
		offset := callsHeaderSize + int(i)*callEntrySize
		entry := *(*CallEntry)(unsafe.Pointer(&c.mem[offset]))

		nameLen := 0
		for nameLen < callsKeySize && entry.Name[nameLen] != 0 {
			nameLen++
		}
		name := string(entry.Name[:nameLen])
		if name == "" {
			continue
		}

		avgWall, avgCpu := float64(0), float64(0)
		if entry.CallCount > 0 {
			avgWall = float64(entry.TotalWallNs) / float64(entry.CallCount) / 1e6
			avgCpu = float64(entry.TotalCpuNs) / float64(entry.CallCount) / 1e6
		}

		ratio := float64(0)
		if entry.TotalWallNs > 0 {
			ratio = float64(entry.TotalCpuNs) / float64(entry.TotalWallNs)
			if ratio > 1 {
				ratio = 1
			}
		}

		out = append(out, CallStatSnapshot{
			Name:         name,
			CallCount:    entry.CallCount,
			TotalWallMs:  float64(entry.TotalWallNs) / 1e6,
			TotalCpuMs:   float64(entry.TotalCpuNs) / 1e6,
			AvgWallMs:    avgWall,
			AvgCpuMs:     avgCpu,
			MinWallMs:    float64(entry.MinWallNs) / 1e6,
			MaxWallMs:    float64(entry.MaxWallNs) / 1e6,
			MemDeltaKB:   float64(entry.TotalMemDelta) / 1024,
			CpuWallRatio: ratio,
		})
	}

	return requestID, out
}
