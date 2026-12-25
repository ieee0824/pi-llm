//go:build ffnalternatives

package main

import (
	"math"
	"slices"
	"testing"
)

func TestCausalReuse(t *testing.T) {
	// Misses in a pair cannot supply the other half. The next pair sees
	// the second miss in a one-slot FIFO. An odd last hit counts once.
	data := []float32{1, 2, 2, 2, 2, 2}
	want := []float32{10, 11, 12, 12, 12, 12}
	got := []float32{10, 11, 12, 13, 14, 15}
	h, b := reuseRows(data, got, 1, 1, 1, 1)
	if h != 3 || b != 1 || !slices.Equal(got, want) {
		t.Fatal(h, b, got)
	}
	if similar([]float32{0}, []float32{math.Float32frombits(0x80000000)}, true) != -1 {
		t.Fatal("bit equality")
	}
}
func TestApproximateReuse(t *testing.T) {
	// Hits should not propagate.  The third vector is close to the
	// second but far from the retained original.
	a := []float32{1, 0, 1, .2, 1, 0, 1, .4}
	out := []float32{10, 11, 20, 21, 30, 31, 40, 41}
	h, b := reuseRows(a, out, 2, 1, 4, .97)
	if h != 2 || b != 1 || !slices.Equal(out, []float32{10, 11, 10, 11, 10, 11, 40, 41}) {
		t.Fatal(h, b, out)
	}
}
