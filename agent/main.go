package main

import (
	"fmt"
	"time"
)

func main() {
	fmt.Println("Nebula agent starting...")

	size := HeaderSize + Capacity*EventSize

	mem, err := OpenSharedMemory("/dev/shm/nebula_shm", size)
	if err != nil {
		panic(err)
	}

	ring := NewRing(mem)
	agg := NewAggregator()

	StartAPI(agg)

	exportTicker := time.NewTicker(5 * time.Second)
	readTicker := time.NewTicker(1 * time.Second)

	defer exportTicker.Stop()
	defer readTicker.Stop()

	count := 0

	for {
		select {
		case <-readTicker.C:
			fmt.Printf("Read %d events last second\n", count)
			count = 0

		case <-exportTicker.C:
			// FIX: export dans une goroutine dédiée pour ne pas bloquer la
			// boucle de lecture pendant l'écriture disque. On prend le snapshot
			// ici (dans la goroutine principale) pour éviter tout problème de
			// cohérence, puis on délègue l'I/O.
			snapshot := agg.Snapshot()
			go func(snap map[string]uint64) {
				if err := WriteFlamegraph("out.txt", snap); err != nil {
					fmt.Printf("flamegraph export error: %v\n", err)
				} else {
					fmt.Printf("Exported flamegraph with %d stacks\n", len(snap))
				}
			}(snapshot)

		default:
			ev, ok := ring.ReadEvent()
			if !ok {
				time.Sleep(100 * time.Microsecond)
				continue
			}

			count++
			agg.Add(ev)
		}
	}
}
