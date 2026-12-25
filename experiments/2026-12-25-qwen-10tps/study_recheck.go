//go:build qwenstudy

package main

import (
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"math"
	"slices"
)

// Discover the best exact score inside the compressed candidate set only
// when its global winner was lost. Other cases are known from inclusion.
func (t *laneTable) recovered(raw float32, x, v, emb []float32) float32 {
	out := make([]float32, laneRows)
	product(v, t.table, out, 1, laneRows, laneWidth)
	for i := range 192 {
		a, b := i, i+192
		if out[a] < out[b] {
			a, b = b, a
		}
		for j := i + 384; j < laneRows; j += 192 {
			if out[j] > out[a] {
				a, b = j, a
			} else if out[j] > out[b] {
				b = j
			}
		}
		for _, id := range []int{a, b} {
			raw = max(raw, embedScore(emb, x, id))
		}
	}
	for id := laneRows; id < pieces; id++ {
		raw = max(raw, embedScore(emb, x, id))
	}
	return raw
}
func embedScore(emb, x []float32, id int) float32 {
	var sum float32
	for k, v := range x {
		sum += v * emb[id*d+k]
	}
	return sum
}
func recheckStudy() {
	riskMode = true
	ids := frozenGate()
	emb := model()[q.Emb]
	tab := buildLanes(emb, ids, work+"/basis128.bin")
	tab.queryTransform(work + "/tune32-x.bin")
	margin := frozenMargin()
	weights := []float32{1, 2, 4}
	var calls, loss [3][7][7]int
	n, miss := 0, 0
	for g, grp := range auditGroups() {
		rows := guardData(emb, grp, ids, 6144)
		i := 0
		for _, s := range grp {
			h := make([]float32, laneWidth*s.Tail)
			product(s.Hidden, tab.basis, h, s.Tail, laneWidth, d)
			for j, id := range s.Top {
				r := rows[i]
				i++
				if j == 0 {
					continue
				}
				n++
				m := margin(r.scores)
				if m > 0 && r.miss1 {
					panic("extra fast-path miss")
				}
				if m > 0 {
					continue
				}
				prefix := s.IDs[:len(s.IDs)-s.Tail+j]
				outside := !tab.fixed[id] && !slices.Contains(prefix, id)
				v := h[j*laneWidth:][:laneWidth]
				lost := outside && tab.rank(id, v) > 2
				raw := r.scores[0]
				gain := float32(0)
				if outside {
					x := s.Hidden[j*d:][:d]
					top := embedScore(emb, x, id)
					if lost {
						miss++
						top = tab.recovered(raw, x, v, emb)
					}
					gain = max(0, top-raw)
				}
				if math.IsNaN(float64(gain)) {
					panic("bad score")
				}
				for a, w := range weights {
					for k := range 7 {
						if m+gain*w < float32(-4-k) {
							calls[a][k][g]++
						} else if lost {
							loss[a][k][g]++
						}
					}
				}
			}
		}
	}
	fmt.Printf("prefix=%d lost_without_recheck=%d\n", n, miss)
	for a, w := range weights {
		for k := range 7 {
			c, m := 0, 0
			for g := range 7 {
				c += calls[a][k][g]
				m += loss[a][k][g]
			}
			fmt.Printf("gain=%g cut=%d calls=%d %v added_ms=%.4f remain=%d %v\n", w, -4-k, c, calls[a][k], 38*float64(c)/float64(n), m, loss[a][k])
		}
	}
}
