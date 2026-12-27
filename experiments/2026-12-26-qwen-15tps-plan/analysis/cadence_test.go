//go:build ignore

package main

import "testing"

func cadenceFixture(pairs int, durations ...int) sample {
	r := sample{answer: answer{elapsed: []int{2e6}, s: map[string]int{"verified": pairs}}}
	for _, dt := range durations {
		r.elapsed = append(r.elapsed, r.elapsed[len(r.elapsed)-1]+dt)
		r.s["decode_us"] += dt
	}
	return r
}

func TestCadencePreservesCalls(t *testing.T) {
	var d cadenceStudy
	d.add(cadenceFixture(1, 100000, 130000, 50, 110000, 90000, 80000))
	d.add(cadenceFixture(0, 70000))
	b := d.bins[4]
	if b.one != 5 || b.pair != 1 || b.pairUS != 130050 || b.oneUS != 450000 || b.longMin != 70000 || b.shortMax != 50 || b.steps() != 7 {
		t.Fatal(b)
	}
	n, us := d.whatIf()
	if len(d.extra) != 1 || n != 1 || us != 510100 {
		t.Fatal(d.extra, n, us)
	}
}
func TestCadenceRequiresEvidence(t *testing.T) {
	var d cadenceStudy
	d.add(cadenceFixture(0, 10000, 20000))
	if n, us := d.whatIf(); n != 0 || us != 30000 {
		t.Fatal(n, us)
	}
	for _, dt := range []int{0, 500, 1000, 9999} {
		expectReject(t, func() { var x cadenceStudy; x.add(cadenceFixture(0, 100000, dt)) })
	}
	expectReject(t, func() { var x cadenceStudy; x.add(cadenceFixture(2, 100000, 40, 60)) })
}
func TestCadenceCrosses64(t *testing.T) {
	var d cadenceStudy
	a := []int{130000, 100}
	for range 62 {
		a = append(a, 100000)
	}
	d.add(cadenceFixture(1, a...))
	// Positions 64 and 65 use the price at 64, not a missing price at 65.
	n, us := d.whatIf()
	if n != 31 || us != 32*130100 || d.extra[n-1].bucket != 0 || d.bins[1].one != 1 {
		t.Fatal(n, us, d.bins)
	}
}
