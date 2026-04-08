package main

import (
	"fmt"
	"time"
)

func main() {
	fmt.Println("Nebula agent starting...")

	// Shm sampling (ring buffer)
	size := HeaderSize + Capacity*EventSize
	mem, err := OpenSharedMemory("/dev/shm/nebula_shm", size)
	if err != nil {
		panic(fmt.Sprintf("sampling shm: %v", err))
	}

	// Shm call stats (comptage d'appels)
	callsShm, err := OpenCallStatsShm("/dev/shm/nebula_calls")
	if err != nil {
		// Non fatal : le profiler fonctionne sans le comptage d'appels
		fmt.Printf("[WARN] call stats shm unavailable: %v\n", err)
		callsShm = nil
	}

	ring := NewRing(mem)
	agg := NewAggregator()
	callStore := NewCallStatsStore()

	StartAPI(agg, ring, callStore)

	exportTicker := time.NewTicker(5 * time.Second)
	readTicker := time.NewTicker(1 * time.Second)
	resetTicker := time.NewTicker(5 * time.Minute)

	defer exportTicker.Stop()
	defer readTicker.Stop()
	defer resetTicker.Stop()

	count := 0
	var lastRequestID uint64

	for {
		select {
		case <-readTicker.C:
			dropped := ring.DroppedCount()
			agg.UpdateDropped(dropped)
			if dropped > 0 {
				fmt.Printf("[WARN] %d events droppés (ring plein)\n", dropped)
			}
			fmt.Printf("Read %d events/s\n", count)
			count = 0

			// Vérifier si de nouvelles call stats sont disponibles
			if callsShm != nil {
				if reqID, stats := callsShm.ReadIfNew(); len(stats) > 0 {
					callStore.Add(reqID, stats)
					fmt.Printf("[calls] request %d: %d fonctions tracées\n", reqID, len(stats))
				}
			}

		case <-exportTicker.C:
			snapshot := agg.Snapshot()
			go func(snap map[string]uint64) {
				if err := WriteFlamegraph("out.txt", snap); err != nil {
					fmt.Printf("flamegraph export error: %v\n", err)
				}
			}(snapshot)

		case <-resetTicker.C:
			fmt.Println("[nebula] reset automatique (fenêtre 5min)")
			agg.Reset()

		default:
			ev, ok := ring.ReadEvent()
			if !ok {
				time.Sleep(100 * time.Microsecond)
				continue
			}

			count++

			if lastRequestID != 0 && ev.RequestID != lastRequestID {
				agg.FinalizeRequest(lastRequestID)
			}
			lastRequestID = ev.RequestID

			agg.Add(ev)
		}
	}
}
