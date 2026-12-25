//go:build qwenstudy

package main

import (
	"cmp"
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"math"
	"slices"
)

type statsFF struct {
	N            int
	Mean, Impact []float64
}

func ffKeys() map[string]int {
	keys := map[string]int{}
	for l := range q.L {
		keys[q.Layer(l, "mlp.down_proj.weight")] = l
	}
	return keys
}
func fitFF(m q.Model, batches int) []statsFF {
	var set []sample
	load("calibration", &set)
	for i := range batches {
		var v []sample
		load(shard(i), &v)
		set = append(set, v[:4]...)
	}
	keys := ffKeys()
	s := make([]statsFF, q.L)
	for i := range s {
		s[i] = statsFF{0, make([]float64, q.F), make([]float64, q.F)}
	}
	for _, z := range set {
		r := &reference{m: m}
		r.observe = func(key string, x []float32, k int) {
			idx, ok := keys[key]
			if !ok {
				return
			}
			if k != q.F {
				panic("incorrect shape")
			}
			a := &s[idx]
			a.N += len(x) / k
			for j, v := range x {
				a.Mean[j%q.F] += float64(v)
				a.Impact[j%q.F] += float64(v) * float64(v)
			}
		}
		r.forward(z.IDs[:len(z.IDs)-1], 1)
	}
	for key, l := range keys {
		a := &s[l]
		w := make([]float64, q.F)
		for j, v := range m[key] {
			w[j%q.F] += float64(v) * float64(v)
		}
		for j := range w {
			a.Mean[j] /= float64(a.N)
			a.Impact[j] = (a.Impact[j]/float64(a.N) - a.Mean[j]*a.Mean[j]) * w[j]
		}
	}
	fmt.Printf("calibration n=%d sequences=%d batches=%d\n", s[0].N, len(set), batches)
	return s
}
func importanceOrder(st statsFF, block int) []int {
	ids := make([]int, q.F/block)
	impact := make([]float64, len(ids))
	for i := range ids {
		ids[i] = i
		for _, v := range st.Impact[i*block:][:block] {
			impact[i] += v
		}
	}
	slices.SortFunc(ids, func(a, b int) int {
		if c := cmp.Compare(impact[b], impact[a]); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
	var out []int
	for _, i := range ids {
		for j := range block {
			out = append(out, i*block+j)
		}
	}
	return out
}

type prMetric struct {
	N, Same, Both, Label int
	Loss                 float64
}

func (a *prMetric) add(scores []float32, s *sample, i int) {
	best, sec := top(scores)
	if best == s.Top[i] {
		a.Same++
		if sec == s.Runner[i] {
			a.Both++
		}
	}
	want := s.IDs[len(s.IDs)-s.Tail+i]
	if best == want {
		a.Label++
	}
	var z float64
	for _, v := range scores {
		z += math.Exp(float64(v - scores[best]))
	}
	a.Loss += math.Log(z) + float64(scores[best]-scores[want])
	a.N++
}
func scorePrune(m q.Model, set []sample, observe func(string, []float32, int)) [2]prMetric {
	var result [2]prMetric
	for j, s := range set {
		idx := 0
		if j >= 6 {
			idx = 1
		}
		r := reference{m: m, observe: observe}
		y := r.forward(s.IDs[:len(s.IDs)-1], s.Tail)
		for i := range s.Tail {
			result[idx].add(y[i*q.V:][:pieces], &s, i)
		}
	}
	return result
}
func (p prMetric) show(tag string, base prMetric) {
	fmt.Printf("%s n=%d same=%d (%.4f%%) top2=%d label=%d nll=%.6f delta=%+.6f\n", tag, p.N, p.Same, 100*float64(p.Same)/float64(p.N), p.Both, p.Label, p.Loss/float64(p.N), (p.Loss-base.Loss)/float64(p.N))
}
func pruneStudy() {
	m := model()
	var set []sample
	load("dev", &set)
	batches := readInt(2, 10)
	stats := fitFF(m, batches)
	save("ff", stats)
	keys := ffKeys()
	base := scorePrune(m, set, nil)
	for i, a := range base {
		a.show(fmt.Sprintf("full set=%d", i), a)
	}
	for _, block := range []int{1, 32} {
		var order [q.L][]int
		for i, a := range stats {
			order[i] = importanceOrder(a, block)
		}
		for _, width := range []int{4608, 4096, 3840, 3456, 3072} {
			rows := scorePrune(m, set, func(key string, x []float32, k int) {
				l, ok := keys[key]
				if !ok {
					return
				}
				for t := 0; t < len(x); t += q.F {
					for _, j := range order[l][width:] {
						x[t+j] = float32(stats[l].Mean[j])
					}
				}
			})
			for i, a := range rows {
				a.show(fmt.Sprintf("block=%d width=%d set=%d", block, width, i), base[i])
			}
		}
	}
}
