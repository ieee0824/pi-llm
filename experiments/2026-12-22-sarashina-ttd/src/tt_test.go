//go:build sarafm && darwin && cgo

package main

import (
	"math"
	"testing"
)

func TestTTShapes(t *testing.T) {
	for _, s := range []ttShape{ttUp, ttDown} {
		var chain ttChain
		count := 0
		for i := range 4 {
			a, b := 16, 16
			if i == 0 {
				a = 1
			}
			if i == 3 {
				b = 1
			}
			n := a * b * s.m[i] * s.n[i]
			chain[i] = ttCore{s.m[i], s.n[i], a, b, make([]float64, n)}
			count += n
		}
		y, mac := chain.apply(make([]float64, len(s.offsets(false))))
		if count != 22912 || mac != 962560 || len(y) != len(s.offsets(true)) {
			t.Fatal(count, mac, len(y))
		}
	}
}

func TestTTSmall(t *testing.T) {
	for _, d := range []ttShape{
		{[4]int{2, 3, 2, 1}, [4]int{3, 2, 1, 2}},
		{[4]int{2, 1, 3, 2}, [4]int{3, 3, 2, 1}},
	} {
		nr, nc := len(d.offsets(true)), len(d.offsets(false))
		w := make([]float64, nr*nc)
		for i := range w {
			w[i] = math.Cos(float64(i*i+13*i)) + float64(i%11)
		}
		for _, rank := range []int{1, 2, 99} {
			cores, loss := d.decompose(w, rank)
			m := cores.dense()
			e, err := ttDifference(w, m)
			if math.Abs(loss-err)/e > 1e-10 || (rank == 99 && err/e > 1e-21) {
				t.Fatal(rank, loss, err, e)
			}
			for col := range nc {
				x := make([]float64, nc)
				x[col] = 1
				y, _ := cores.apply(x)
				for i, v := range y {
					if math.Abs(v-m[i*nc+col]) > 1e-10 {
						t.Fatal("contraction", i, col, v, m[i*nc+col])
					}
				}
			}
		}
		for i := range w {
			w[i] = 1
		}
		a, _ := d.decompose(w, 1)
		q, r := ttDifference(w, a.dense())
		if r/q > 1e-20 {
			t.Fatal("rank one", r/q)
		}
	}
}
