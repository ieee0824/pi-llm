//go:build qwenstudy

package main

import (
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"math"
	"time"
)

// Offline labels only. Never used in a decision on the Pi. Two different
// static shortlists can share the same full vocabulary projection.
type marginRow struct {
	F         []float32
	Margin    float32
	Miss, Alt bool
}
type tails [2][]marginRow

func tailStudy() {
	riskMode = true
	var dev, valid []sample
	load("dev", &dev)
	load(shard(12), &valid)
	ids := [2][]int{frequency(12), freqCount(12, 6)}
	rank := make([]uint8, pieces)
	for i, r := range ids {
		for _, k := range r[:6144] {
			rank[k] |= 1 << i
		}
	}
	emb := model()[q.Emb]
	groups := [][]sample{dev[:2], dev[2:5], dev[5:6], dev[6:], valid}
	for g := range 8 {
		var set []sample
		load(extendedShard(g), &set)
		groups = append(groups, set)
	}
	start := time.Now()
	for i, set := range groups {
		var row tails
		var x [2][]screenDatum
		for j := range 2 {
			x[j] = guardData(emb, set, ids[j], 6144)
		}
		count, mismatch := 0, 0
		for _, s := range set {
			first := make([]int, pieces)
			for j, k := range s.IDs {
				if first[k] == 0 {
					first[k] = j + 1
				}
			}
			const batch = 128
			y := make([]float32, q.V*min(batch, s.Tail))
			for a := 0; a < s.Tail; a += batch {
				n := min(batch, s.Tail-a)
				product(s.Hidden[a*d:], emb, y, n, q.V, d)
				for k := range n {
					offset := len(s.IDs) - s.Tail + a + k
					peak := [2]float32{-1e9, -1e9}
					for t, z := range y[k*q.V:][:pieces] {
						if z <= peak[0] && z <= peak[1] {
							continue
						}
						if first[t] != 0 && first[t] <= offset {
							continue
						}
						if rank[t]&1 == 0 && z > peak[0] {
							peak[0] = z
						}
						if rank[t]&2 == 0 && z > peak[1] {
							peak[1] = z
						}
					}
					for j := range 2 {
						ex := x[j][count]
						gap := ex.scores[0] - peak[j]
						if (gap < 0) != ex.miss1 {
							mismatch++
						}
						if math.IsNaN(float64(gap)) || math.Abs(float64(gap)) > 1000 {
							panic("bad margin")
						}
						row[j] = append(row[j], marginRow{ex.scores, gap, ex.miss1, ex.miss2})
					}
					count++
				}
			}
		}
		save(fmt.Sprintf("margins-%02d", i), row)
		fmt.Printf("set=%d n=%d top1_disagreements=%d elapsed=%.1fs\n", i, count, mismatch, time.Since(start).Seconds())
	}
}
