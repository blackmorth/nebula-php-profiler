package main

import (
	"encoding/json"
	"fmt"
	"net/http"
)

func BuildFlatFlamegraph(snapshot map[string]uint64) ([]byte, error) {
	out := map[string]interface{}{
		"type":       "flat",
		"unit":       "nanoseconds",
		"samples":    snapshot,
		"aggregates": snapshot,
	}

	return json.Marshal(out)
}

func StartAPI(agg *Aggregator) {
	http.HandleFunc("/profile", func(w http.ResponseWriter, r *http.Request) {
		// CORS permissif pour dev
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

		if r.Method == "OPTIONS" {
			return
		}

		snapshot := agg.Snapshot()
		data, err := BuildFlatFlamegraph(snapshot)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Write(data)
	})

	go func() {
		fmt.Println("Agent API listening on :8082")
		http.ListenAndServe(":8082", nil)
	}()

}
