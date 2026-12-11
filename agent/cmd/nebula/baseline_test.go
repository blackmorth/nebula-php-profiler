package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/profile"
)

func measured(wallMs float64, queries float64, functions map[string]uint64) measure {
	m := measure{HTTPStatus: 200, Link: "http://127.0.0.1:8082/",
		Metrics: map[string]float64{"wall": wallMs * 1e6, "cpu": 10e6, "memory": 2 << 20, "sql.count": queries, "sql.time": 4e6}}
	for name, ns := range functions {
		m.Functions = append(m.Functions, profile.Function{Name: name, SelfNs: ns})
	}
	return m
}

func TestAPullRequestIsComparedWithItsBase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "measures.json")
	save(path, map[string]savedRequest{"GET /cart": savedOf(measured(20, 3, map[string]uint64{"App\\Cart::total": 2e6, "PDO::query": 5e6}))})
	save(path, map[string]savedRequest{"GET /": savedOf(measured(5, 0, nil))})
	base, err := readSaved(path)
	if err != nil || len(base.Requests) != 2 {
		t.Fatalf("saved twice: %v %v", base.Requests, err)
	}

	var b strings.Builder
	now := measured(30, 5, map[string]uint64{"App\\Cart::total": 9e6, "PDO::query": 5.5e6})
	writeMarkdown(&b, "GET /cart", now, nil, 1, &base)
	want := "### GET /cart — no budget · **50% slower** than the base\n\n" +
		"HTTP 200 · 30.0 ms · CPU 10.0 ms · memory 2.0 MB · 5 SQL queries in 4.0 ms\n\n" +
		"| Compared with the base | Base | Now | Change |\n|---|---|---|---|\n" +
		"| `wall` | 20.0 ms | 30.0 ms | +50% |\n" +
		"| `cpu` | 10.0 ms | 10.0 ms | = |\n" +
		"| `memory` | 2.0 MB | 2.0 MB | = |\n" +
		"| `sql.count` | 3 | 5 | +2 |\n\n" +
		"| Functions that changed most (self time) | Base | Now | Change |\n|---|---|---|---|\n" +
		"| `App\\Cart::total` | 2.0 ms | 9.0 ms | +350% |\n\n"
	if b.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", b.String(), want)
	}

	b.Reset()
	writeMarkdown(&b, "GET /new", now, nil, 1, &base)
	if !strings.HasPrefix(b.String(), "### GET /new — no budget · new, not measured on the base\n") {
		t.Errorf("a request the base did not measure: %s", b.String())
	}
}

func TestSmallOrNoisyChangesAreNotCalledOut(t *testing.T) {
	for _, tc := range []struct{ base, now float64 }{{2, 2.9}, {100, 115}} {
		c := compare(savedOf(measured(tc.base, 0, nil)), measured(tc.now, 0, nil))
		if v := c.verdict(); v != "" {
			t.Errorf("%v → %v ms: %q", tc.base, tc.now, v)
		}
	}
	if got := change("memory", 1000, 1001); got != "=" {
		t.Errorf("a change that rounds to 0%%: %s", got)
	}
	if got := change("wall", 0, 2e6); got != "new" {
		t.Errorf("a function absent from the base: %s", got)
	}
	one := compare(savedOf(measured(20, 0, map[string]uint64{"f": 1e6})), measured(20, 0, map[string]uint64{"f": 2e6, "g": 1e6}))
	if len(one.Functions) != 0 {
		t.Errorf("a function one sample apart: %+v", one.Functions)
	}
	if v := compare(savedOf(measured(100, 0, nil)), measured(70, 0, nil)).verdict(); v != "30% faster than the base" {
		t.Errorf("faster: %q", v)
	}
}

func TestAMissingBaselineFileIsNoBaseline(t *testing.T) {
	saved, err := readSaved(filepath.Join(t.TempDir(), "none.json"))
	if err != nil || len(saved.Requests) != 0 {
		t.Errorf("%v %v", saved, err)
	}
}
