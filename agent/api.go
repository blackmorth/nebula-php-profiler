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
	CpuNs    uint64         `json:"cpu_ns"`
	SelfNs   uint64         `json:"self_ns"`
	SelfCpu  uint64         `json:"self_cpu_ns"`
	MemPeak  uint64         `json:"mem_peak_bytes,omitempty"`
	Children []*ProfileNode `json:"children,omitempty"`
}

type treeNode struct {
	node     *ProfileNode
	children map[string]*treeNode
}

func buildTree(wall, cpu, mem map[string]uint64) *ProfileNode {
	root := &treeNode{node: &ProfileNode{Name: "root"}, children: make(map[string]*treeNode)}
	for stack, value := range wall {
		if stack == "" {
			continue
		}
		parts := strings.Split(stack, "->")
		cur := root
		cur.node.ValueNs += value
		cur.node.CpuNs += cpu[stack]
		for _, part := range parts {
			child, ok := cur.children[part]
			if !ok {
				child = &treeNode{node: &ProfileNode{Name: part}, children: make(map[string]*treeNode)}
				cur.children[part] = child
			}
			child.node.ValueNs += value
			child.node.CpuNs += cpu[stack]
			if mem[stack] > child.node.MemPeak {
				child.node.MemPeak = mem[stack]
			}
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
	out := &ProfileNode{Name: n.node.Name, ValueNs: n.node.ValueNs, CpuNs: n.node.CpuNs, MemPeak: n.node.MemPeak}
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
	cw, cc := uint64(0), uint64(0)
	for _, child := range out.Children {
		cw += child.ValueNs
		cc += child.CpuNs
	}
	if out.ValueNs > cw {
		out.SelfNs = out.ValueNs - cw
	}
	if out.CpuNs > cc {
		out.SelfCpu = out.CpuNs - cc
	}
	return out
}

func applyThreshold(n *ProfileNode, thresholdNs uint64, keep bool) *ProfileNode {
	if n == nil {
		return nil
	}
	out := &ProfileNode{Name: n.Name, ValueNs: n.ValueNs, CpuNs: n.CpuNs,
		SelfNs: n.SelfNs, SelfCpu: n.SelfCpu, MemPeak: n.MemPeak}
	for _, child := range n.Children {
		if f := applyThreshold(child, thresholdNs, child.ValueNs >= thresholdNs); f != nil {
			out.Children = append(out.Children, f)
		}
	}
	if keep || len(out.Children) > 0 {
		return out
	}
	return nil
}

func inferTransactionName(wall map[string]uint64) string {
	var top string
	var topV uint64
	for s, v := range wall {
		if v > topV {
			topV = v
			top = s
		}
	}
	if top == "" {
		return "unknown"
	}
	return strings.Split(top, "->")[0]
}

func corsOrigin() string {
	if v := os.Getenv("NEBULA_CORS_ORIGIN"); v != "" {
		return v
	}
	return "*"
}

func dropRate(samples, dropped uint64) float64 {
	if t := samples + dropped; t > 0 {
		return float64(dropped) / float64(t) * 100
	}
	return 0
}

func StartAPI(agg *Aggregator, listener *Listener, callStore *CallStatsStore) {
	mux := http.NewServeMux()
	origin := corsOrigin()

	cors := func(w http.ResponseWriter) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	}

	// ── /profile — flamegraph wall+cpu+mémoire+endpoints ──────────────
	mux.HandleFunc("/profile", func(w http.ResponseWriter, r *http.Request) {
		cors(w)
		if r.Method == http.MethodOptions {
			w.WriteHeader(204)
			return
		}
		snap := agg.FullSnapshot()

		// Collapse par défaut (?collapse=0 pour l'arbre brut)
		raw := buildTree(snap.WallCounts, snap.CpuCounts, snap.MemPeak)
		if r.URL.Query().Get("collapse") != "0" {
			raw = CollapseTree(raw, raw.ValueNs)
		}
		tree := applyThreshold(raw, 10*1_000_000, true)

		out := map[string]interface{}{
			"type":         "full",
			"unit":         "nanoseconds",
			"total_ns":     tree.ValueNs,
			"total_cpu_ns": tree.CpuNs,
			"tree":         tree,
			"endpoints":    summarizeEndpoints(snap.Endpoints),
			"meta": map[string]interface{}{
				"samples":          snap.TotalSamples,
				"dropped_events":   snap.DroppedTotal,
				"drop_rate_pct":    dropRate(snap.TotalSamples, snap.DroppedTotal),
				"window_ms":        snap.SinceMs,
				"transaction_name": inferTransactionName(snap.WallCounts),
				"generated_at":     time.Now().UTC().Format(time.RFC3339),
			},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
	})

	// ── /requests — dernières requêtes ────────────────────────────────
	mux.HandleFunc("/requests", func(w http.ResponseWriter, r *http.Request) {
		cors(w)
		if r.Method == http.MethodOptions {
			w.WriteHeader(204)
			return
		}
		snap := agg.FullSnapshot()
		reqs := snap.Requests
		sort.Slice(reqs, func(i, j int) bool { return reqs[i].RequestID > reqs[j].RequestID })

		type reqOut struct {
			RequestID uint64            `json:"request_id"`
			URI       string            `json:"uri"`
			WallMs    float64           `json:"wall_ms"`
			CpuMs     float64           `json:"cpu_ms"`
			PeakMemMB float64           `json:"peak_mem_mb"`
			Samples   uint64            `json:"samples"`
			TopStacks map[string]uint64 `json:"top_stacks"`
			// Call stats de cette requête si disponibles
			CallStats []CallStatSnapshot `json:"call_stats,omitempty"`
		}
		out := make([]reqOut, 0, len(reqs))
		for _, rp := range reqs {
			type kv struct {
				k string
				v uint64
			}
			var pairs []kv
			for k, v := range rp.Stacks {
				pairs = append(pairs, kv{k, v})
			}
			sort.Slice(pairs, func(i, j int) bool { return pairs[i].v > pairs[j].v })
			top := make(map[string]uint64)
			for i, p := range pairs {
				if i >= 3 {
					break
				}
				top[p.k] = p.v
			}

			out = append(out, reqOut{
				RequestID: rp.RequestID,
				URI:       rp.URI,
				WallMs:    float64(rp.WallNs) / 1e6,
				CpuMs:     float64(rp.CpuNs) / 1e6,
				PeakMemMB: float64(rp.PeakMemory) / (1024 * 1024),
				Samples:   rp.Samples,
				TopStacks: top,
				// call stats de cette requête exacte
				CallStats: callStore.GetByRequest(rp.RequestID),
			})
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
	})

	// ── /calls — top fonctions (comptage + wall + cpu + mémoire) ──────
	// C'est la réponse directe à "combien de fois a-t-on bouclé dans X ?"
	mux.HandleFunc("/calls", func(w http.ResponseWriter, r *http.Request) {
		cors(w)
		if r.Method == http.MethodOptions {
			w.WriteHeader(204)
			return
		}

		sortBy := r.URL.Query().Get("sort") // calls | avg_wall | total_cpu | total_wall
		limitS := r.URL.Query().Get("limit")
		limit := 50
		if limitS != "" {
			fmt.Sscanf(limitS, "%d", &limit)
		}

		top := callStore.GlobalTop(limit, sortBy)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"sort":    sortBy,
			"limit":   limit,
			"entries": top,
		})
	})

	// ── /reset ────────────────────────────────────────────────────────
	mux.HandleFunc("/reset", func(w http.ResponseWriter, r *http.Request) {
		cors(w)
		if r.Method == http.MethodOptions {
			w.WriteHeader(204)
			return
		}
		agg.Reset()
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"reset":true}`))
	})

	srv := &http.Server{
		Addr: ":8082", Handler: mux,
		ReadTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second,
	}

	go func() {
		fmt.Println("Agent API :8082")
		fmt.Println("  /profile   flamegraph wall+cpu+mémoire+endpoints")
		fmt.Println("  /requests  dernières requêtes avec call stats")
		fmt.Println("  /calls     top fonctions (sort=calls|avg_wall|total_cpu)")
		fmt.Println("  /reset     vider l'agrégat")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Printf("API error: %v\n", err)
		}
	}()
}

// ── helpers endpoints ────────────────────────────────────────────────

type endpointSummary struct {
	URI          string            `json:"uri"`
	RequestCount uint64            `json:"request_count"`
	AvgWallMs    float64           `json:"avg_wall_ms"`
	AvgCpuMs     float64           `json:"avg_cpu_ms"`
	PeakMemoryMB float64           `json:"peak_memory_mb"`
	TopStacks    map[string]uint64 `json:"top_stacks"`
}

func summarizeEndpoints(eps map[string]*EndpointStats) []endpointSummary {
	out := make([]endpointSummary, 0, len(eps))
	for _, ep := range eps {
		avg := func(ns uint64) float64 {
			if ep.RequestCount == 0 {
				return 0
			}
			return float64(ns) / float64(ep.RequestCount) / 1e6
		}
		type kv struct {
			k string
			v uint64
		}
		var pairs []kv
		for k, v := range ep.Stacks {
			pairs = append(pairs, kv{k, v})
		}
		sort.Slice(pairs, func(i, j int) bool { return pairs[i].v > pairs[j].v })
		top := make(map[string]uint64)
		for i, p := range pairs {
			if i >= 5 {
				break
			}
			top[p.k] = p.v
		}
		out = append(out, endpointSummary{
			URI: ep.URI, RequestCount: ep.RequestCount,
			AvgWallMs: avg(ep.TotalWallNs), AvgCpuMs: avg(ep.TotalCpuNs),
			PeakMemoryMB: float64(ep.PeakMemory) / (1024 * 1024), TopStacks: top,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RequestCount > out[j].RequestCount })
	return out
}
