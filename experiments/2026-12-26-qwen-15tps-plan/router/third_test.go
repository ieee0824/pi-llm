//go:build qwenstudy

package main

import "testing"

func TestThirdHistory(t *testing.T) {
	h := []int{3, 4, 5, 6, 4, 5, 7, 3, 4}
	if v, ok := extraID(h, 5, 3); !ok || v != 6 {
		t.Fatal(v, ok)
	}
	if _, ok := extraID(h, 5, 4); ok {
		t.Fatal("short match")
	}
	if _, ok := extraID([]int{3, 4, 5, 151645, 3, 4}, 5, 3); ok {
		t.Fatal("EOS")
	}
	if _, ok := extraID(make([]int, 4095), 0, 3); ok {
		t.Fatal("KV boundary")
	}
}
func TestThirdBound(t *testing.T) {
	c := costs{100, 130, 130}
	p := [3]costs{c, c, c}
	// A greedy pair at offset 0 would forbid the better triple at 1.
	h := []span3{{pair: true}, {pair: true, can: [3]bool{false, false, true}}, {}, {}}
	v := best3(h, p, 170)
	if v.elapsed(170) != 270 || v.single != 1 || v.triple[2] != 1 {
		t.Fatal(v)
	}
	h[2].pair = true
	if v := best3(h, p, 170); v.elapsed(170) != 260 || v.pair != 2 {
		t.Fatal(v)
	}
}
func TestThirdAcceptance(t *testing.T) {
	c := costs{100, 130, 130}
	p := [3]costs{c, c, c}
	cfg := look3{match: 3}
	for n := 1; n <= 3; n++ {
		rows := []placed{
			{prefix: []int{4}, options: []proposal{{id: 5, logit: 2}}, legal: true, expect: 5},
			{prefix: []int{4, 5}, expect: 6}, {prefix: []int{4, 5, 6}},
		}
		if n < 3 {
			rows[n-1].expect = 99
		}
		r := triples(rows, []int{3, 4, 5, 6, 3, 4, 5, 6, 7}, p, cfg)
		if r.triple[n-1] != 1 || r.single != 3-n {
			t.Fatal(n, r)
		}
	}
	// A request that unexpectedly ends on the first continuation still
	// pays for all three rows. The observed EOS cannot inform the draft.
	r := triples([]placed{{prefix: []int{4}, options: []proposal{{id: 5, logit: 2}}, legal: true, expect: 151645}}, []int{3, 4, 5, 6, 3, 4, 151645}, p, cfg)
	if r.triple[0] != 1 || r.elapsed(170) != 170 {
		t.Fatal(r)
	}
}
