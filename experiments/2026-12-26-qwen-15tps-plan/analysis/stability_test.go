//go:build ignore

package main

import "testing"

func TestControlVariation(t *testing.T) {
	x := variationOf([]int{1000000, 998000, 990000, 1000000})
	if x.min != 990000 || x.max != 1000000 || x.medianSec != .999 || x.pairs != 6 || x.small != 3 || x.full != 0 {
		t.Fatal(x)
	}
	x = variationOf([]int{999999, 1000000, 980000})
	if x.medianSec != .999999 || x.full != 2 || x.small != 2 || x.pairs != 3 {
		t.Fatal(x)
	}
}
