//go:build qwenstudy

package main

import (
	"slices"
	"testing"
)

func TestMix(t *testing.T) {
	idx, n := correspondence([]int{8, 4, 10, -1}, []int{10, 9, 8, 4})
	if n != 2 || !slices.Equal(idx, []int{2, 3, 0, 3}) {
		t.Fatalf("bad correspondence %v %d", idx, n)
	}
	m := []float32{.25, .125, .125, .5}
	a := []float32{0, 0, .25, .75}
	if mixIf(m, a, 25, 100) || !mixIf(m, a, 50, 50) || !slices.Equal(m, []float32{.125, .0625, .1875, .625}) {
		t.Fatal(m)
	}
	if !mixIf(m, a, 100, 100) || !slices.Equal(m, a) {
		t.Fatal(m)
	}
	rows := []placed{{options: []proposal{{id: 1, logit: 2}}, expect: 1, legal: true}, {legal: true}, {legal: true}, {legal: false}}
	if blendCost(rows, [3]costs{}, candidateSetting{cut: .5}, []bool{true, true, true, true}) != 2 {
		t.Fatal("charged a committed token or boundary")
	}
}
