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

	out := map[string]interface{}{
		"type":       "flat",
		"unit":       "nanoseconds",
		"total_ns":   root.ValueNs,
		"samples":    snapshot,
		"aggregates": snapshot,
		"tree":       root,
		"meta": map[string]interface{}{
			"samples":               totalSamples,
			"sample_count":          totalSamples,
			"timeline_threshold_ms": timelineThresholdMs,
			"transaction_name":      transactionName,
		},
	}

	return json.Marshal(out)
}

func buildTree(snapshot map[string]uint64) *ProfileNode {
	root := &treeNode{
		node: &ProfileNode{
			Name:    "root",
			ValueNs: 0,
		},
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
					node: &ProfileNode{
						Name:    part,
						ValueNs: 0,
					},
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

func StartAPI(agg *Aggregator) {
	allowOrigin := os.Getenv("NEBULA_CORS_ALLOW_ORIGIN")
	if allowOrigin == "" {
		allowOrigin = "*"
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/profile", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", allowOrigin)
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

		if r.Method == "OPTIONS" {
			return
		}

		snapshot := agg.Snapshot()
		totalSamples, _ := agg.SampleStats()
		data, err := BuildFlatFlamegraph(snapshot, totalSamples)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Write(data)
	})

	server := &http.Server{
		Addr:              ":8082",
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		fmt.Println("Agent API listening on :8082")
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Printf("API server error: %v\n", err)
		}
	}()
}
