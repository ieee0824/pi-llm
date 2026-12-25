package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func mustFail(t *testing.T, why string, fn func()) {
	t.Helper()
	defer func() {
		r := recover()
		if r == nil || !strings.Contains(fmt.Sprint(r), why) {
			t.Errorf("want failure containing %q, got %v", why, r)
		}
	}()
	fn()
}

func TestPrefixAndBatches(t *testing.T) {
	ids := []int64{1, 2, 3, 4}
	for _, tc := range []struct {
		prev, cur []int64
		want      int
	}{
		{nil, ids, 0}, {ids, []int64{1, 9}, 0}, {ids, ids, 3}, {ids, ids[:3], 2}, {ids[:2], ids, 2}, {ids, []int64{1, 2, 9}, 2},
	} {
		if got := common(tc.prev, tc.cur); got != tc.want {
			t.Errorf("common %v and %v got %d", tc.prev, tc.cur, got)
		}
	}
	if !slices.Equal(chunks(42, 24), []int{40, 42}) || !slices.Equal(chunks(32, 0), []int{16, 32}) {
		t.Fatal("chunk progression")
	}
	for n := 1; n <= 4096; n++ {
		final := (n-1)%16 + 1
		width, pad := layout(n)
		// Direct translation of qinput.h, as an independent oracle.
		w := 1
		if final > 1 {
			w = 2
			if final >= 9 || (final+1)&2 == 0 {
				w = 4
			}
		}
		if width != w || final+pad != (final+w-1)/w*w {
			t.Fatalf("bad Q4 group %d", n)
		}
	}
}

func TestTraceValidation(t *testing.T) {
	a, e := os.ReadFile("qemu/fresh.log")
	if e != nil {
		t.Fatal(e)
	}
	s := string(a)
	mustFail(t, "board fault", func() { parse(strings.NewReader(s), "sim", false) })
	sim := parse(strings.NewReader(s), "sim", true)
	mustFail(t, "simulator time", func() { fold(sim) })
	mustFail(t, "QEMU", func() { simulatedFromWrongImage(t, s) })
	t.Chdir("../..")
	b, e := os.ReadFile(current + "read2-pair.log")
	if e != nil {
		t.Fatal(e)
	}
	s = string(b)
	for _, tc := range []struct{ old, new, why string }{
		{" flags=0", " flags=1", "board fault"}, {" eos=1", " eos=0", "EOS marker"},
		{"TOKEN 2 ", "TOKEN 4 ", "token sequence"}, {" first_us=", " first_us=1", "RESULT disagrees on first_us"},
		{"c7 3477356", "c7 3477357", "timing mismatch"}, {" idle_arm=700000000", " idle_arm=1000000000", "unexpected idle_arm"},
		{"INPUT ", "FAULT bad\nINPUT ", "FAULT bad"}, {" run_arm=", " run_arm=1 run_arm=", "duplicate"},
	} {
		bad := strings.Replace(s, tc.old, tc.new, 1)
		mustFail(t, tc.why, func() { parse(strings.NewReader(bad), "board", false) })
	}
	mustFail(t, "incomplete", func() { parse(strings.NewReader(strings.Split(s, "RESULT ")[0]), "board", false) })
}

func simulatedFromWrongImage(t *testing.T, s string) {
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/fresh.log", []byte(s), 0600); err != nil {
		t.Fatal(err)
	}
	v, e := os.ReadFile("qemu/reuse.log")
	if e != nil {
		t.Fatal(e)
	}
	if err := os.WriteFile(dir+"/reuse.log", []byte(strings.Replace(string(v), "image=", "image=000", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	simulated(dir)
}

func TestDecodeAccounting(t *testing.T) {
	t.Chdir("../..")
	ts := five("read2")
	m, p, d := fold(ts)
	if m["tokens"] != 268 || p["all"] != 20422995 || d["all"] != 21854308 || d["ffn"] != 15974576 {
		t.Fatal("changed reference times")
	}
	for _, tr := range ts {
		g, dt := intervals(tr)
		if int64(len(g))+tr.need("verified") != int64(len(dt)) || sum(dt) != tr.need("decode_us") {
			t.Fatal("merged time mismatch")
		}
	}
	tr := ts[0]
	tr.stats["verified"]--
	mustFail(t, "inferred", func() { intervals(tr) })
	tr.stats["p_out"] = tr.stats["first_us"]
	mustFail(t, "phase overlap", func() { phase(tr, "p") })
}

func TestAllArchivedResults(t *testing.T) {
	const here = "experiments/2026-12-25-qwen-end-to-end"
	t.Chdir("../..")
	results := filepath.Join(here, "results")
	analyze(filepath.Join(here, "qemu"), filepath.Join(results, "issue.tsv"))
	scratch := t.TempDir()
	publish(scratch)
	want, err := filepath.Glob(filepath.Join(results, "*.tsv"))
	if err != nil || len(want) != len(tables)+1 {
		t.Fatalf("unexpected output manifest %v %v", len(want), err)
	}
	for _, file := range want {
		name := filepath.Base(file)
		if name == "issue.tsv" {
			continue
		} // independently reproduced by issue.sh
		ref, e := os.ReadFile(file)
		if e != nil {
			t.Fatal(e)
		}
		out, e := os.ReadFile(filepath.Join(scratch, name))
		if e != nil {
			t.Fatal(e)
		}
		if !bytes.Equal(ref, out) {
			t.Errorf("changed result: %s", name)
		}
	}
}
