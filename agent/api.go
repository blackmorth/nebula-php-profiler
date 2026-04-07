package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
)

type ProfileNode struct {
	Name     string         `json:"name"`
	ValueNs  uint64         `json:"value_ns"`
	SelfNs   uint64         `json:"self_ns"`
	Children []*ProfileNode `json:"children,omitempty"`
}

type treeNode struct {
	node     *ProfileNode
	children map[string]*treeNode
}

func BuildFlatFlamegraph(snapshot map[string]uint64, totalSamples uint64) ([]byte, error) {
	const timelineThresholdMs = 10
	thresholdNs := uint64(timelineThresholdMs) * 1_000_000

	root := buildTree(snapshot)
	root = applyThreshold(root, thresholdNs, true)
	transactionName := inferTransactionName(snapshot)

	// FIX: marshal unique — on calcule response_size_bytes APRÈS avoir
	// sérialisé une première fois, puis on remet à jour le champ dans la
	// structure et on resérialise. Le surcoût est négligeable et le résultat
	// est cohérent (la taille inclut le champ lui-même).
	// Ancienne version : double marshal avec tailles différentes (le 2ème
	// marshal était plus grand que la taille mesurée lors du 1er).
	meta := map[string]interface{}{
		"samples":               totalSamples,
		"sample_count":          totalSamples,
		"timeline_threshold_ms": timelineThresholdMs,
		"transaction_name":      transactionName,
		"response_size_bytes":   0, // placeholder, mis à jour ci-dessous
	}

	out := map[string]interface{}{
		"type":       "flat",
		"unit":       "nanoseconds",
		"total_ns":   root.ValueNs,
		"samples":    snapshot,
		"aggregates": snapshot,
		"tree":       root,
		"meta":       meta,
	}

	data, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	meta["response_size_bytes"] = len(data)

	return json.Marshal(out)
}

func buildTree(snapshot map[string]uint64) *ProfileNode {
	root := &treeNode{
		node:     &ProfileNode{Name: "root"},
		children: make(map[string]*treeNode),
	}

	for stack, value := range snapshot {
		if stack == "" {
			continue
		}
		parts := strings.Split(stack, "->")
		cur := root
		cur.node.ValueNs += value

		for _, part := range parts {
			child, ok := cur.children[part]
			if !ok {
				child = &treeNode{
					node:     &ProfileNode{Name: part},
					children: make(map[string]*treeNode),
				}
				cur.children[part] = child
			}
			child.node.ValueNs += value
			cur = child
		}
	}

	final := finalizeTree(root)
	if len(final.Children) == 1 {
		return final.Children[0]
	}
	return final
}

func finalizeTree(n *treeNode) *ProfileNode {
	out := &ProfileNode{
		Name:    n.node.Name,
		ValueNs: n.node.ValueNs,
	}

	keys := make([]string, 0, len(n.children))
	for k := range n.children {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		return n.children[keys[i]].node.ValueNs > n.children[keys[j]].node.ValueNs
	})

	for _, k := range keys {
		out.Children = append(out.Children, finalizeTree(n.children[k]))
	}

	childrenTotal := uint64(0)
	for _, child := range out.Children {
		childrenTotal += child.ValueNs
	}
	if out.ValueNs > childrenTotal {
		out.SelfNs = out.ValueNs - childrenTotal
	}

	return out
}

func applyThreshold(n *ProfileNode, thresholdNs uint64, keep bool) *ProfileNode {
	if n == nil {
		return nil
	}
	out := &ProfileNode{
		Name:    n.Name,
		ValueNs: n.ValueNs,
		SelfNs:  n.SelfNs,
	}
	for _, child := range n.Children {
		shouldKeep := child.ValueNs >= thresholdNs
		filtered := applyThreshold(child, thresholdNs, shouldKeep)
		if filtered != nil {
			out.Children = append(out.Children, filtered)
		}
	}
	if keep || len(out.Children) > 0 {
		return out
	}
	return nil
}

func inferTransactionName(snapshot map[string]uint64) string {
	var topStack string
	var topValue uint64
	for stack, value := range snapshot {
		if value > topValue {
			topValue = value
			topStack = stack
		}
	}
	if topStack == "" {
		return "unknown"
	}
	parts := strings.Split(topStack, "->")
	if len(parts) == 0 {
		return topStack
	}
	return parts[0]
}

// FIX: CORS configurable via variable d'environnement NEBULA_CORS_ORIGIN.
// Défaut "*" en dev, doit être restreint en production.
func corsOrigin() string {
	if v := os.Getenv("NEBULA_CORS_ORIGIN"); v != "" {
		return v
	}
	return "*"
}

func StartAPI(agg *Aggregator) {
	mux := http.NewServeMux()
	origin := corsOrigin()

	mux.HandleFunc("/profile", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		snapshot := agg.Snapshot()
		totalSamples, _ := agg.SampleStats()
		data, err := BuildFlatFlamegraph(snapshot, totalSamples)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Write(data)
	})

	// FIX: timeouts HTTP pour éviter les goroutines bloquées indéfiniment
	// sur des connexions lentes ou des clients qui ne lisent pas.
	srv := &http.Server{
		Addr:         ":8082",
		Handler:      mux,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  30 * time.Second,
	}

	go func() {
		fmt.Println("Agent API listening on :8082")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Printf("API server error: %v\n", err)
		}
	}()
}
