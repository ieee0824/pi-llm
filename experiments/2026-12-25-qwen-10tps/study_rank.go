//go:build qwenstudy

package main

import (
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"math"
	"math/rand/v2"
	"slices"
)

// A small dense orthogonal subspace fit on calibration hidden states.
// Rank 896 gives the original dot in real arithmetic. Smaller ranks are
// a screening heuristic whose unverified results can omit the winner.
func subspace(set []sample, r int) []float32 {
	var xt []float32
	n := 0
	for _, s := range set {
		n += s.Tail
	}
	xt = make([]float32, q.D*n)
	p := 0
	for _, s := range set {
		for j := range s.Tail {
			for l, v := range s.Hidden[j*q.D:][:q.D] {
				xt[l*n+p] = v
			}
			p++
		}
	}
	cov := make([]float32, q.D*q.D)
	product(xt, xt, cov, q.D, q.D, n)
	g := rand.New(rand.NewPCG(100, 10))
	a := make([]float32, q.D*r)
	b := make([]float32, len(a))
	for i := range a {
		a[i] = g.Float32() - .5
	}
	for iter := range 6 {
		if iter > 0 {
			product(a, cov, b, r, q.D, q.D)
			a, b = b, a
		}
		for j := range r {
			row := a[j*q.D:][:q.D]
			for range 2 {
				for k := range j {
					past := a[k*q.D:][:q.D]
					var dot float64
					for i, v := range row {
						dot += float64(v) * float64(past[i])
					}
					for i, v := range past {
						row[i] -= float32(dot) * v
					}
				}
			}
			var mag float64
			for _, v := range row {
				mag += float64(v) * float64(v)
			}
			if !(mag > 0) {
				panic("degenerate basis")
			}
			inv := float32(1 / math.Sqrt(mag))
			for i := range row {
				row[i] *= inv
			}
		}
	}
	return a
}
func approxQ4(w []float32) {
	for base := 0; base < len(w); base += 32 {
		row := w[base:][:32]
		var peak float32
		for _, v := range row {
			if math.Abs(float64(v)) > math.Abs(float64(peak)) {
				peak = v
			}
		}
		scale := peak / (-8)
		if scale == 0 {
			continue
		}
		for k, v := range row {
			row[k] = float32(min(7, max(-8, math.Round(float64(v/scale))))) * scale
		}
	}
}
func rankStudy() {
	var fit, dev []sample
	load("calibration", &fit)
	load("dev", &dev)
	m := model()
	basis := subspace(fit, 256)
	save("basis", basis)
	for _, rank := range []int{64, 96, 128, 192, 256} {
		w := make([]float32, q.V*rank)
		product(m[q.Emb], basis, w, q.V, rank, q.D)
		approxQ4(w)
		var values [3][2][]int
		for _, s := range dev {
			k := 2
			if s.Kind == "final" || s.Kind == "final-pair" {
				k = 0
			} else if s.Kind == "final-512" {
				k = 1
			}
			h := make([]float32, s.Tail*rank)
			y := make([]float32, s.Tail*q.V)
			product(s.Hidden, basis, h, s.Tail, rank, q.D)
			product(h, w, y, s.Tail, q.V, rank)
			for j := range s.Tail {
				scores := y[j*q.V:][:pieces]
				hist := s.IDs[:len(s.IDs)-s.Tail+j]
				for l, id := range []int{s.Top[j], s.Runner[j]} {
					pos := 1
					if id >= 3840 && id < 151643 && !slices.Contains(hist, id) {
						for i, v := range scores {
							if v > scores[id] || (v == scores[id] && i < id) {
								pos++
							}
						}
					}
					values[k][l] = append(values[k][l], pos)
				}
			}
		}
		for k, group := range values {
			for l, v := range group {
				slices.Sort(v)
				fmt.Printf("dims=%d head_B=%d kind=%d alt=%d n=%d median=%d p90=%d p99=%d max=%d", rank, q.V*rank*5/8, k, l, len(v), v[len(v)/2], v[len(v)*90/100], v[len(v)*99/100], v[len(v)-1])
				for _, limit := range []int{16, 64, 256, 1024, 4096} {
					n, _ := slices.BinarySearch(v, limit+1)
					fmt.Printf(" miss@%d=%d", limit, len(v)-n)
				}
				fmt.Println()
			}
		}
	}
}
