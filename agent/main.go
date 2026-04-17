package main

import (
	"flag"
	"fmt"
	"os"
	"time"
)

func main() {
	socketPath := flag.String("socket", "/run/nebula/nebula.sock", "Chemin du socket Unix")
	flag.Parse()

	// Permettre l'override par variable d'environnement
	if env := os.Getenv("NEBULA_SOCK_PATH"); env != "" {
		*socketPath = env
	}

	fmt.Printf("Nebula agent starting (socket: %s)\n", *socketPath)

	listener, err := NewListener(*socketPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FATAL: cannot create socket: %v\n", err)
		os.Exit(1)
	}
	defer listener.Close()

	agg := NewAggregator()
	callStore := NewCallStatsStore()

	// Démarrer la boucle de réception dans une goroutine dédiée
	go listener.Run(agg, callStore)

	StartAPI(agg, listener, callStore)

	exportTicker := time.NewTicker(5 * time.Second)
	statsTicker := time.NewTicker(10 * time.Second)
	resetTicker := time.NewTicker(5 * time.Minute)

	defer exportTicker.Stop()
	defer statsTicker.Stop()
	defer resetTicker.Stop()

	fmt.Printf("Listening for PHP workers on %s\n", *socketPath)
	fmt.Println("API available on :8082")

	for {
		select {
		case <-statsTicker.C:
			dropped := listener.DroppedCount()
			snap := agg.FullSnapshot()
			if dropped > 0 {
				fmt.Printf("[WARN] %d datagrams droppés (buffer plein ou agent en retard)\n", dropped)
				agg.UpdateDropped(dropped)
			}
			fmt.Printf("[stats] %d samples · %d stacks · %d endpoints\n",
				snap.TotalSamples, len(snap.WallCounts), len(snap.Endpoints))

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
		}
	}
}
