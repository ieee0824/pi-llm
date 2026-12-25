//go:build qwenstudy

package main

import (
	"fmt"
	"math"
	"os"
	"slices"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// Fields 0..15 match the original risk test. The extra quantities
// summarize the winning rank, recent vocabulary, and the competition
// between static high and low frequency bands.
func extendedRisk(x []float32) []float32 {
	y := make([]float32, 0, 36)
	for _, j := range []int{0, 10, 13, 15, 16, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28} {
		y = append(y, x[j])
	}
	rank := float32(math.Floor(float64(x[12])/math.Ln2 + 1e-5))
	y = append(y, x[11], rank, x[14]/100)
	// Upper-tail variation and interactions. Avoid exp/log in firmware.
	for _, i := range []int{2, 7, 10, 13, 15} {
		y = append(y, y[i]*y[i]*.05)
	}
	for _, i := range []int{0, 1, 2, 7, 10, 13, 15} {
		y = append(y, (rank-6)*y[i]*.1)
	}
	for _, i := range []int{0, 1, 2, 7, 10, 13, 15} {
		y = append(y, y[16]*y[i])
	}
	return y
}
func bandStudy() {
	var sets [7][]screenDatum
	for i := range 13 {
		var t tails
		load(fmt.Sprintf("margins-%02d", i), &t)
		k := min(i, 5)
		if i >= 11 {
			k = 6
		}
		for _, r := range t[1] {
			sets[k] = append(sets[k], screenDatum{extendedRisk(r.F), r.Miss, r.Alt})
		}
	}
	var union [7][]bool
	for k, s := range sets {
		union[k] = make([]bool, len(s))
	}
	for _, n := range []int{16, 18, 19, 24, 31, 38} {
		use := make([]int, n)
		for i := range use {
			use[i] = i
		}
		fit := weightedRisk(sets[5], use, 1, 30000)
		a := make([]float32, len(fit.W))
		for j, x := range fit.W {
			a[j] = -float32(x)
		}
		score := func(v []float32) float32 {
			z := a[0]
			for i, x := range v[:n] {
				z += x * a[i+1]
			}
			return z
		}
		worst := float32(-1e20)
		for _, s := range sets {
			for _, r := range s {
				if r.miss1 {
					worst = max(worst, score(r.scores))
				}
			}
		}
		var sq float64
		for _, r := range sets[5] {
			d := float64(score(r.scores) - worst)
			sq += d * d
		}
		limit := worst + .025*float32(math.Sqrt(sq/float64(len(sets[5]))))
		var buf []byte
		for _, x := range append(slices.Clone(a), limit) {
			buf = q.LE.AppendUint32(buf, math.Float32bits(x))
		}
		check(os.WriteFile(fmt.Sprintf("%s/band-%d.bin", work, n), buf, 0644))
		fmt.Printf("n=%d cutoff=%v full%%/union_full%%/runner", n, limit)
		for k, s := range sets {
			full, all, alt := 0, 0, 0
			for j, r := range s {
				keep := score(r.scores) > limit
				union[k][j] = union[k][j] || keep
				if !keep {
					full++
				}
				if !union[k][j] {
					all++
				} else if r.miss1 {
					panic("miss")
				} else if r.miss2 {
					alt++
				}
			}
			fmt.Printf(" %.2f/%.2f/%d", 100*float64(full)/float64(len(s)), 100*float64(all)/float64(len(s)), alt)
		}
		fmt.Println()
	}
}
