//go:build ffnalternatives && darwin && cgo

package main

import (
	"math"
	"slices"
	"testing"
)

func TestSVD(t *testing.T) {
	b := thin([]float64{0, 4, 0, 0, 0, 0, 0, 3, 0, 0}, 5, 2, 2)
	x := []float32{0, 4, 3, 0, 0}
	dst := make([]float32, len(x))
	r := projectRow(x, b, 1, dst, true)
	if math.Abs(r-.6) > 1e-8 || !slices.Equal(dst, []float32{0, 4, 0, 0, 0}) {
		t.Fatal(r, dst)
	}
	if projectRow(x, b, 2, dst, true) > 1e-7 || !slices.Equal(dst, x) {
		t.Fatal(dst)
	}
	p := plan{eps: .5}
	if p.observe([2]float64{.4, .7}, 2) || !p.observe([2]float64{.2, .3}, 2) || !p.observe([2]float64{.5, .9}, 1) || p.used != 2 || p.both != 1 || p.hits != 4 {
		t.Fatal(p)
	}
}
