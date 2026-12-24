package main

import (
	"math"
	"slices"
	"testing"
)

func TestProjection(t *testing.T) {
	x := []float32{1, 2, 3, 4, 5, 6}
	w := []float32{1, 0, -1, 0, 1, 0}
	y := make([]float32, 4)
	product(x, w, y, 2, 2, 3)
	if !slices.Equal(y, []float32{-2, 2, -2, 5}) {
		t.Fatal(y)
	}
}
func TestReferenceMetric(t *testing.T) {
	a := []float32{0, 3, 1}
	if s := compare(a, a, 1); s.Match != 1 || s.KL != 0 || math.Abs(s.NLL-0.169846) > 1e-5 {
		t.Fatal(s)
	}
	if s := compare(a, []float32{3, 0, 1}, 1); s.Match != 0 || s.KL <= 0 {
		t.Fatal(s)
	}
}
func TestSplit(t *testing.T) {
	seen := map[string]bool{}
	for _, data := range [][]example{calibrate, choose, confirm, moreCode, recheck} {
		for _, item := range data {
			if item.Question == "" || item.Answer == "" || seen[item.Question] {
				t.Fatal(item)
			}
			seen[item.Question] = true
		}
	}
}
