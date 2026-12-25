//go:build qwenstudy

package main

import (
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"slices"
)

func safetyStudy() {
	riskMode = true
	ids := frozenGate()
	emb := model()[q.Emb]
	tab := buildLanes(emb, ids, work+"/basis128.bin")
	tab.queryTransform(work + "/tune32-x.bin")
	margin := frozenMargin()
	cuts := []float32{-1, -2, -3, -4, -5, -6, -7, -8, -10, -12, -16}
	var calls, loss [11][7]int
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
				lost := !tab.fixed[id] && !slices.Contains(s.IDs[:len(s.IDs)-s.Tail+j], id) && (m > 0 || tab.rank(id, h[j*laneWidth:][:laneWidth]) > 2)
				if lost {
					miss++
				}
				for k, cut := range cuts {
					if m < cut {
						calls[k][g]++
					} else if lost {
						loss[k][g]++
					}
				}
			}
		}
	}
	fmt.Printf("prefix=%d top1_excluded=%d\n", n, miss)
	for k, cut := range cuts {
		c, m := 0, 0
		for g := range 7 {
			c += calls[k][g]
			m += loss[k][g]
		}
		fmt.Printf("cut=%g calls=%d %v added_ms=%.4f remain=%d %v\n", cut, c, calls[k], 31*float64(c)/float64(n), m, loss[k])
	}
}
