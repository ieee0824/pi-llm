//go:build ignore

package main

import (
	"fmt"
	"slices"
	"testing"
)

func expectReject(t *testing.T, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Error("expected failure")
		}
	}()
	f()
}
func TestRotation(t *testing.T) {
	var order []sample
	for k, o := range []string{"1243", "2314", "3421", "4132"} {
		for _, d := range o {
			v, c := []string{"old", "old", "trial", "trial"}[d-'1'], []string{"A", "D", "A", "D"}[d-'1']
			for j := range 12 {
				order = append(order, sample{stage: "final", q: (j+3*k)%12 + 1, variant: v, opt: c, block: fmt.Sprint(k, d), pass: k + 1})
			}
		}
	}
	if checkTrial(order) != "trial" {
		t.Fatal("trial")
	}
	order[0], order[12] = order[12], order[0]
	expectReject(t, func() { checkTrial(order) })
	expectReject(t, func() { checkTrial(order[1:]) })
}
func TestBootstrapStrataAndPairing(t *testing.T) {
	var a [12]paired
	for i := range a {
		a[i] = paired{2, 100000, 50000}
		if i >= 6 {
			a[i] = paired{1, 200000, 100000}
		}
	}
	for i, z := range bootstrap(a) {
		for _, p := range z {
			if p != []float64{10, 20, 10}[i] {
				t.Fatal(z)
			}
		}
	}
	for i := range a {
		a[i] = paired{i + 1, 10000, 10000}
	}
	z := bootstrap(a)
	if z[0][1] >= z[0][2] || z[2] != [3]float64{} || bootstrap(a) != z {
		t.Fatal(z)
	}
}
func TestBootstrapPercentile(t *testing.T) {
	if percentile([]float64{1, 2, 8}, .75) != 5 || medianUs([]int{1e6, 3e6}) != 2 {
		t.Fatal("interpolation")
	}
	if reaches(statsGroup{s: map[string]int{"tokens": 15, "decode_us": 1000001}}) || !reaches(statsGroup{s: map[string]int{"tokens": 15, "decode_us": 1000000}}) {
		t.Fatal("rounded threshold")
	}
}

func TestDetailsUseOneCopyOfTheText(t *testing.T) {
	rows := make([]sample, 4)
	for i, us := range []int{1000001, 1000000, 999999, 1100000} {
		rows[i] = sample{answer: answer{ids: slices.Repeat([]int{1}, 15),
			s: map[string]int{"tokens": 16, "eos": 1, "verified": 5, "proposed": 7, "decode_us": us}}}
	}
	g, passed := detailCounts(rows)
	if g.tokens != 15 || g.four != 11 || g.n4 != 12 || g.n16 != 0 || g.eos != 1 || passed != 2 {
		t.Fatal(g, passed)
	}
	expectReject(t, func() { detailCounts(rows[:3]) })
	rows[3].s["verified"]++
	expectReject(t, func() { detailCounts(rows) })
}
func TestCadenceAcrossBoundary(t *testing.T) {
	r := sample{answer: answer{s: map[string]int{"verified": 1, "decode_us": 6300100}}}
	for i := range 64 {
		r.elapsed = append(r.elapsed, 2000000+i*100000)
	}
	r.elapsed = append(r.elapsed, r.elapsed[63]+100)
	a, b := timeBins(r, false), timeBins(r, true)
	if a[1].us != 100 || a[0].steps != 63 || b[0].pairs != 1 || b[0].steps != 64 || b[0].us != 6300100 || b[1].steps != 0 {
		t.Fatal(a, b)
	}
	r.s["verified"] = 0
	expectReject(t, func() { timeBins(r, true) })
	r.elapsed[2] = r.elapsed[1]
	expectReject(t, func() { timeBins(r, false) })
}
func TestRepetitions(t *testing.T) {
	var g repeated
	g.add(slices.Repeat([]int{42}, 24), 1)
	g.add([]int{42, 42, 42}, 0)
	if g.texts != 2 || g.eos != 1 || g.tokens != 27 || g.four != 20 || g.n4 != 21 || g.sixteen != 8 || g.n16 != 9 || g.loops != 1 || g.longest != 24 {
		t.Fatal(g)
	}
}
