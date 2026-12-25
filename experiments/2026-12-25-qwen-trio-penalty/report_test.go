package main

import (
	"fmt"
	"go/parser"
	"go/token"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRep4(t *testing.T) {
	for _, v := range []struct {
		ids    []int
		dup, n int
	}{
		{nil, 0, 0}, {[]int{1, 2, 3}, 0, 0}, {[]int{1, 2, 3, 4}, 0, 1},
		{[]int{3, 3, 3, 3, 3, 3}, 2, 3},
		{[]int{1, 2, 3, 4, 1, 2, 3, 4}, 1, 5},
		{[]int{1, 2, 3, 4, 0, 1, 2, 3, 4, 0, 1, 2, 3, 4}, 6, 11},
	} {
		d, n := rep4(v.ids)
		if d != v.dup || n != v.n {
			t.Fatal(v, d, n)
		}
	}
}

func TestLoop(t *testing.T) {
	for _, tc := range []struct{ period, length, span int }{
		{1, 23, 0}, {1, 24, 24}, {8, 23, 0}, {8, 25, 24}, {12, 24, 0}, {13, 141, 130}, {64, 192, 192}, {65, 195, 0},
	} {
		ids := []int{1001, 1002}
		for i := 0; i < tc.length; i++ {
			ids = append(ids, i%tc.period)
		}
		p, n := loop(append(ids, 1003))
		if n != tc.span || n != 0 && p != tc.period {
			t.Fatal(tc, p, n)
		}
	}
}

func TestLongDuplicateWithGap(t *testing.T) {
	block := []int{9, 3, 10, 0, 7, 1, 13, 6, 4, 2, 8, 14, 5, 15, 11, 12}
	ids := slices.Concat(block, []int{16}, block)
	if d, n := rep16(ids); d != 1 || n != 18 {
		t.Fatal(d, n)
	}
	if p, _ := loop(ids); p != 0 {
		t.Fatal("two separated blocks do not constitute a loop")
	}
}

func TestTimingAndIsolation(t *testing.T) {
	a := answer{ids: []int{4, 4, 4, 4, 4}, elapsed: []int{20, 22, 23, 26, 27, 30}, s: map[string]int{"tokens": 6, "first_us": 20, "total_us": 30, "decode_us": 10, "eos": 1}}
	var g group
	g.add(a, 4)
	g.add(a, 4)
	if g.dup != 2 || g.windows != 4 || g.prefixDup != 0 || g.prefixWindows != 2 || g.visible != 10 || g.steps != 10 || g.us != 20 || g.prefixSteps != 6 || g.prefixUS != 12 || g.eos != 2 {
		t.Fatal(g)
	}
	if fields := strings.Count(g.row(), "\t"); fields != strings.Count(columns, "\t") {
		t.Fatal(fields, columns)
	}
	if !math.IsNaN(ratio(0, 0)) {
		t.Fatal("undefined fraction")
	}
}

func TestRotation(t *testing.T) {
	a, b := expected("check1", 8), expected("check2", 8)
	for i := 0; i < 8; i++ {
		slices.Reverse(b[4*i : 4*i+4])
	}
	if len(a) != 32 || !slices.Equal(a, b) || a[4] != "2-B" || a[31] != "8-C" {
		t.Fatal(a, b)
	}
	if !slices.Equal(expected("dev", 4)[:7], []string{"1-A", "2-A", "3-A", "4-A", "1-B", "1-C", "1-D"}) {
		t.Fatal("dev order")
	}
}

func TestIdenticalVisiblePrefix(t *testing.T) {
	a := answer{ids: []int{1, 2, 3, 9}, elapsed: []int{45, 55, 66, 87}}
	b := answer{ids: []int{1, 2, 3}, elapsed: []int{25, 48, 64, 100}}
	if n, x, y := identical(a, b); n != 2 || x != 21 || y != 39 {
		t.Fatal(n, x, y)
	}
	b.ids[1] = 0
	if n, x, y := identical(a, b); n != 0 || x != 0 || y != 0 {
		t.Fatal(n, x, y)
	}
}

func TestOfflineView(t *testing.T) {
	ids := []int{3, 3, 3, 3, 3, 3, 0, 3, 3, 3, 3}
	if m := marks(ids); !slices.Equal(m, []displaySegment{{4, 2}, {10, 1}}) {
		t.Fatal(m)
	}
	r := map[string]answer{}
	for _, c := range "ABCD" {
		r["1-"+string(c)] = answer{ids: ids, elapsed: make([]int, len(ids)),
			text: "</pre><script>alert(1)</script>", prompt: "<img onerror=1>",
			s: map[string]int{"tokens": len(ids), "decode_us": 10}}
	}
	out := t.TempDir()
	writePage(out, map[string]map[string]answer{"dev": r})
	page := readFile(filepath.Join(out, "report.html"))
	if strings.Contains(page, "<script>") || strings.Contains(page, "<img ") || strings.Contains(page, "ZgotmplZ") || !strings.Contains(page, "&lt;script&gt;") {
		t.Fatal("unsafe or broken output")
	}
}

// Parse fences only. No model output is compiled, imported or executed.
func TestRecordedGoSyntax(t *testing.T) {
	for _, q := range []string{"dev/4", "check1/1", "check1/3"} {
		for _, c := range "ABCD" {
			path := fmt.Sprintf("device/%s-%c.log", q, c)
			a := parse(path, string(c), "", false, nil)
			_, rest, start := strings.Cut(a.text, "```go\n")
			body, _, end := strings.Cut(rest, "\n```")
			if !start || !end {
				t.Errorf("%s: missing Go fence", path)
				continue
			}
			if _, e := parser.ParseFile(token.NewFileSet(), path, body, parser.SkipObjectResolution); e != nil {
				t.Error(e)
			}
		}
	}
}

func TestRejectDamagedTrace(t *testing.T) {
	const path = "device/dev/4-D.log"
	good := readFile(path)
	parse(path, "D", "", false, nil)
	for _, bad := range []struct{ from, to string }{
		{"repeat_n=4", "repeat_n=1"},
		{"flags=0 ", "flags=1 "},
		{"run_arm=1000000000", "run_arm=700000000"},
		{"TOKEN 2 ", "TOKEN 3 "},
		{"[done]\n", ""},
		{"text=\"", "text=\"mismatch"},
	} {
		t.Run(bad.from, func(t *testing.T) {
			data := strings.Replace(good, bad.from, bad.to, 1)
			if data == good {
				t.Fatal("fixture did not match")
			}
			tmp := filepath.Join(t.TempDir(), "bad.log")
			if err := os.WriteFile(tmp, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if recover() == nil {
					t.Fatal("accepted corrupted trace")
				}
			}()
			parse(tmp, "D", "", false, nil)
		})
	}
}
