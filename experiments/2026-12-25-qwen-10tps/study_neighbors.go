//go:build qwenstudy

package main

import (
	"fmt"
	"math"
	"slices"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// Rank the nearest words outside the static shortlist. Only this
// diagnostic uses the known winner to check whether it would be found.
const seeds = 6144

type missingWord struct {
	best    []int
	correct int
}

func neighborCases(emb []float32, ids []int, set []sample) []missingWord {
	fixed := make([]bool, pieces)
	w := make([]float32, seeds*d)
	for j, t := range ids[:seeds] {
		fixed[t] = true
		copy(w[j*d:][:d], emb[t*d:][:d])
	}
	var xs []float32
	var wanted []int
	for _, s := range set {
		for i, t := range s.Top {
			if !fixed[t] && !slices.Contains(s.IDs[:len(s.IDs)-s.Tail+i], t) {
				xs = append(xs, s.Hidden[i*d:][:d]...)
				wanted = append(wanted, t)
			}
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	sc := make([]float32, len(wanted)*seeds)
	product(xs, w, sc, len(wanted), seeds, d)
	var out []missingWord
	for j, t := range wanted {
		row := sc[j*seeds:][:seeds]
		var best []int
		for i, v := range row {
			if len(best) == 32 && v <= row[best[31]] {
				continue
			}
			k := len(best)
			for k > 0 && v > row[best[k-1]] {
				k--
			}
			best = slices.Insert(best, k, i)
			best = best[:min(len(best), 32)]
		}
		out = append(out, missingWord{best, t})
	}
	return out
}

// Center the calibration features before computing their covariance.
func neighborTransform() []float32 {
	var x []float32
	for i := 0; i < 6; i++ {
		var set []sample
		load(extendedShard(i), &set)
		for _, s := range set {
			for j := 0; j < s.Tail; j += 8 {
				x = append(x, s.Hidden[j*d:][:d]...)
			}
		}
	}
	n := len(x) / d
	xt := make([]float32, len(x))
	transData(x, xt, n, d)
	for i := range d {
		v := xt[n*i:][:n]
		var sum float64
		for _, z := range v {
			sum += float64(z)
		}
		avg := float32(sum / float64(n))
		for k := range v {
			v[k] -= avg
		}
	}
	c := make([]float32, d*d)
	product(xt, xt, c, d, d, n)
	return c
}
func neighborRows(emb []float32, ids []int, cov []float32) [][]int {
	z := emb
	if cov != nil {
		z = make([]float32, len(emb))
		product(emb, cov, z, pieces, d, d)
	}
	inv := make([]float32, pieces)
	for i := range pieces {
		var norm float64
		for j, v := range z[d*i:][:d] {
			norm += float64(v) * float64(emb[i*d+j])
		}
		if norm > 1e-9 {
			inv[i] = float32(1 / math.Sqrt(norm))
		}
	}
	repeat := make([]bool, pieces)
	for _, id := range ids[:seeds] {
		repeat[id] = true
	}
	near := make([][]int, seeds)
	const batch = 128
	w := make([]float32, batch*d)
	y := make([]float32, batch*pieces)
	for j := 0; j < seeds; j += batch {
		for i, t := range ids[j : j+batch] {
			copy(w[d*i:][:d], z[d*t:][:d])
		}
		product(w, emb, y, batch, pieces, d)
		for r := range batch {
			v := y[r*pieces:][:pieces]
			best := make([]int, 0, 129)
			for i, x := range v {
				if repeat[i] {
					continue
				}
				s := x * inv[i]
				v[i] = s
				if len(best) == 128 && s <= v[best[127]] {
					continue
				}
				k := len(best)
				for k > 0 && s > v[best[k-1]] {
					k--
				}
				best = slices.Insert(best, k, i)
				best = best[:min(len(best), 128)]
			}
			near[j+r] = best
		}
	}
	return near
}
func neighborStudy() {
	var dev, valid []sample
	load("dev", &dev)
	load(shard(12), &valid)
	emb := model()[q.Emb]
	ids := freqCount(12, 6)
	var cases [7][]missingWord
	for g, set := range [][]sample{dev[:2], dev[2:5], dev[5:6], dev[6:], valid} {
		cases[g] = neighborCases(emb, ids, set)
	}
	for i := range 8 {
		var set []sample
		load(extendedShard(i), &set)
		g := 5 + i/6
		cases[g] = append(cases[g], neighborCases(emb, ids, set)...)
	}
	for _, mode := range []string{"cosine", "teacher"} {
		var cov []float32
		if mode == "teacher" {
			cov = neighborTransform()
		}
		table := neighborRows(emb, ids, cov)
		for _, k := range []int{4, 16, 32} {
			for _, m := range []int{16, 64, 128} {
				fmt.Printf("%s top=%d neighbors=%d covered", mode, k, m)
				for _, g := range cases {
					hit := 0
					for _, x := range g {
						for _, r := range x.best[:k] {
							if slices.Contains(table[r][:m], x.correct) {
								hit++
								break
							}
						}
					}
					fmt.Printf(" %d/%d", hit, len(g))
				}
				fmt.Println()
			}
		}
	}
}
