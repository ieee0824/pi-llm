//go:build sarafm

package main

import (
	"math"
	"slices"
	"testing"
)

func TestGEMMTiles(t *testing.T) {
	const n, k, m = 3, 20, 5
	x, b, y, want := make([]float32, n*k), make([]float32, m*k), make([]float32, n*m), make([]float32, n*m)
	for i := range x {
		x[i] = float32(i%7 - 3)
	}
	for i := range b {
		b[i] = float32(i%9 - 4)
	}
	for i := range n {
		for j := range m {
			for l := range k {
				want[i*m+j] += x[i*k+l] * b[j*k+l]
			}
		}
	}
	for i := 0; i < m; i += 3 {
		for l := 0; l < k; l += 12 {
			a := tile{i, l, min(m-i, 3), min(k-l, 12)}
			var part []float32
			for j := range a.m {
				off := (i+j)*k + l
				part = append(part, b[off:off+a.k]...)
			}
			gemm(a, x, part, y, n, k, m)
		}
	}
	if !slices.Equal(y, want) {
		t.Fatalf("got %v want %v", y, want)
	}
}
func TestIsolationAndCausality(t *testing.T) {
	a := architecture{D: 8, H: 4, Head: 2, KV: 2, Theta: 500000}
	q, k := make([]float32, 3*8), make([]float32, 3*4)
	v := []float32{0, 2, 4, 6, 2, 4, 6, 8, 10, 12, 14, 16}
	out := a.attend([]int{0, 2, 3}, q, k, v)
	if !slices.Equal(out, []float32{0, 2, 0, 2, 4, 6, 4, 6, 1, 3, 1, 3, 5, 7, 5, 7, 10, 12, 10, 12, 14, 16, 14, 16}) {
		t.Fatal(out)
	}
	x := []float32{1, 0, 1, 0}
	a.rotate(x, 1, 2)
	if x[0] != 1 || x[1] != 0 || math.Abs(float64(x[2])-math.Cos(1)) > 1e-6 || math.Abs(float64(x[3])-math.Sin(1)) > 1e-6 {
		t.Fatal(x)
	}
}
func TestSegmentTail(t *testing.T) {
	w := make([]float32, 16*384)
	for i := range w {
		w[i] = float32(i%15 - 7)
	}
	q, e := segment(w, 16, 384, 256)
	if e.SSE != 0 || e.Zero != (len(w)+7)/15 || !slices.Equal(w, unentropy(entropy(q), 16, 384, 256).floats()) {
		t.Fatal(e)
	}
}
func TestUnigram(t *testing.T) {
	v := vocab{normal: map[string]piece{"甲": {0, -1}, "乙": {1, -2}, "甲乙": {2, -10}, "丙": {3, -5}, "乙丙": {4, -1}}, longest: 6, names: []string{"甲", "乙", "甲乙", "丙", "乙丙"}}
	if !slices.Equal(v.encode("甲乙丙"), []int{0, 4}) {
		t.Fatal("did not maximize piece scores")
	}
}
