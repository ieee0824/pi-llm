//go:build qwenstudy

package main

import (
	"math"
	"slices"
	"testing"
)

func TestUnseenFollowerAndPrefixIsolation(t *testing.T) {
	id, p := observedNext([]int{3, 4, 5, 3, 4, 8, 3, 4}, []int{0, 3, 4}, false)
	if id != 8 || p != 1./3 {
		t.Fatal(id, p)
	}
	id, p = observedNext([]int{1, 2, 3, 4, 9}, []int{1, 2, 3, 4}, true)
	if id != 9 || p != .8 {
		t.Fatal(id, p)
	}
	if _, p = observedNext([]int{7, 8}, []int{7, 8}, true); p != 0 {
		t.Fatal("invented follower")
	}
	history := []int{1, 2, 3, 4, 9, 1, 2, 3, 72, 46}
	orig := slices.Clone(history)
	x := costs{100, 130, 130}
	if v := nextPrice(history[:8], 4, x, future{depth: 1, strong: true}); math.Abs(v-50) > 1e-10 {
		t.Fatal(v)
	}
	nextPrice(history[:8], 4, x, future{depth: 3, strong: true})
	if !slices.Equal(history, orig) {
		t.Fatal("replay mutated")
	}
}
func TestWaitForOpportunity(t *testing.T) {
	c := costs{100, 130, 130}
	rows := []placed{
		{prefix: []int{1, 2, 3, 4, 9, 1, 2, 3}, options: []proposal{{id: 4, logit: -.1}}, legal: true, expect: 4},
		{options: []proposal{{id: 9, logit: 3}}, legal: true, expect: 9},
		{},
	}
	fee := [3]costs{c, c, c}
	f := future{depth: 1, strong: true}
	if v := policy(rows, fee, f); v.tries != 1 || v.hits != 1 || v.ms != 230 {
		t.Fatal(v)
	}
	rows[0].expect = 99
	if v := policy(rows, fee, f); v.ms != 230 {
		t.Fatal("future leak", v)
	}
	if v := policy(rows, fee, future{name: "price"}); v.ms != 260 || v.tries != 2 {
		t.Fatal(v)
	}
}
