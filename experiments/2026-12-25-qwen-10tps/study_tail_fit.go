//go:build qwenstudy

package main

import (
	"fmt"
	"math"
	"slices"
)

func fitTail(rows []marginRow, use []int, cost float64) riskFit {
	n := len(use) + 1
	m := riskFit{slices.Clone(use), make([]float64, n)}
	x := make([]float64, n)
	x[0] = 1
	for iter := range 24 {
		a := make([][]float64, n)
		b := make([]float64, n)
		for i := range n {
			a[i] = make([]float64, n)
			if i != 0 {
				a[i][i] = 10
			}
		}
		for _, r := range rows {
			y := float64(r.Margin)
			w := 1.
			if iter > 0 && m.score(r.F) > y {
				w = cost
			}
			for i, k := range use {
				x[i+1] = float64(r.F[k])
			}
			for i, v := range x {
				b[i] += w * v * y
				for j := 0; j <= i; j++ {
					a[i][j] += w * v * x[j]
				}
			}
		}
		solveSPD(a, b)
		step := 0.
		for j := range b {
			step = max(step, math.Abs(m.W[j]-b[j]))
		}
		m.W = b
		if step < 1e-7 {
			break
		}
	}
	return m
}
func tailFit() {
	var sets [2][7][]marginRow
	for i := range 13 {
		var data tails
		load(fmt.Sprintf("margins-%02d", i), &data)
		g := min(i, 5)
		if i >= 11 {
			g = 6
		}
		for j := range 2 {
			sets[j][g] = append(sets[j][g], data[j]...)
		}
	}
	for j := range 2 {
		fmt.Println("extra frequency shards", j*6)
		for t, use := range [][]int{
			{0, 3, 6, 8, 10, 11, 12, 13, 14},
			{0, 10, 11, 13, 15, 16, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28},
			{0, 3, 6, 8, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29},
		} {
			for _, p := range []float64{1, 30, 500} {
				f := fitTail(sets[j][5], use, p)
				limit := -1e6
				for _, rows := range sets[j] {
					for _, r := range rows {
						if r.Miss {
							limit = max(limit, f.score(r.F))
						}
					}
				}
				fmt.Printf("model%d cost %.0f use=%v w=%v\n", t, p, f.Use, f.W)
				for _, change := range []float64{0, -.5, -1, -2} {
					fmt.Printf("t=%d penalty=%.0f cutoff=%.4f shift=%+.1f full_percent/missed", t, p, limit+change, change)
					for _, rows := range sets[j] {
						back, miss := 0, 0
						for _, r := range rows {
							if f.score(r.F) <= limit+change {
								back++
							} else if r.Miss {
								miss++
							}
						}
						fmt.Printf(" %.2f/%d", 100*float64(back)/float64(len(rows)), miss)
					}
					fmt.Println()
				}
			}
		}
	}
}
