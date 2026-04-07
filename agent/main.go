package main

import (
	"fmt"
	"sync/atomic"
	"time"
)

func main() {
	fmt.Println("Nebula agent starting...")

	modernSize := HeaderSize + Capacity*EventSize
	legacySize := LegacyHeaderSize + Capacity*LegacyEventSize

	agg := NewAggregator()
	StartAPI(agg)

	var ring *Ring
	for {
		var mem []byte
		var err error

		mem, err = OpenSharedMemory("/dev/shm/nebula_shm", modernSize)
		if err != nil {
			mem, err = OpenSharedMemory("/dev/shm/nebula_shm", legacySize)
		}
		if err != nil {
			fmt.Printf("shared memory not ready (%v), retrying in 1s...\n", err)
			time.Sleep(1 * time.Second)
			continue
		}

		ring, err = NewRing(mem)
		if err != nil {
			fmt.Printf("invalid ring layout (%v), retrying in 1s...\n", err)
			time.Sleep(1 * time.Second)
			continue
		}
		break
	}

	exportTicker := time.NewTicker(5 * time.Second)
	readTicker := time.NewTicker(1 * time.Second)

	defer exportTicker.Stop()
	defer readTicker.Stop()

	var count uint64
	exportBusy := int32(0)

	for {
		select {
		case <-readTicker.C:
			fmt.Printf("Read %d events last second\n", atomic.SwapUint64(&count, 0))

		case <-exportTicker.C:
			if !atomic.CompareAndSwapInt32(&exportBusy, 0, 1) {
				continue
			}
			snapshot := agg.Snapshot()
			go func(s map[string]uint64) {
				defer atomic.StoreInt32(&exportBusy, 0)
				if err := WriteFlamegraph("out.txt", s); err != nil {
					fmt.Printf("flamegraph export error: %v\n", err)
					return
				}
				fmt.Printf("Exported flamegraph with %d stacks\n", len(s))
			}(snapshot)

		default:
			ev, ok := ring.ReadEvent()
			if !ok {
				time.Sleep(100 * time.Microsecond)
				continue
			}

			atomic.AddUint64(&count, 1)
			agg.Add(ev)
		}
	}
}
