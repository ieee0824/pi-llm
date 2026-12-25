//go:build qwenstudy

package main

import (
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"math"
	"math/rand/v2"
	"slices"
)

type laneData struct {
	h            []float32
	ids          []int
	table, trans []float32
}

func tuneStudy() {
	ids := frozenGate()
	emb := model()[q.Emb]
	tab := buildLanes(emb, ids, work+"/basis128.bin")
	var probe []rescueCase
	load("probe-miss", &probe)
	const rows = laneRows / 192
	var parts [192]laneData
	var input []string
	input = append(input, "calibration")
	for i := range 12 {
		input = append(input, shard(i))
		if i < 6 {
			input = append(input, broadShard(i), extendedShard(i))
		}
	}
	n := 0
	for _, name := range input {
		var samples []sample
		load(name, &samples)
		for _, s := range samples {
			for j, id := range s.Top {
				for _, i := range []int{id, s.Runner[j]} {
					if i >= laneRows || tab.fixed[i] {
						continue
					}
					z := &parts[i%192]
					z.h = append(z.h, s.Hidden[j*d:][:d]...)
					z.ids = append(z.ids, i/192)
					n++
				}
			}
		}
	}
	fmt.Printf("train outside top and runner n=%d\n", n)
	for i := range 192 {
		z := &parts[i]
		for j := i; j < laneRows; j += 192 {
			z.table = append(z.table, tab.table[j*laneWidth:][:laneWidth]...)
		}
		z.trans = transposeN(z.table, laneWidth)
	}
	w := slices.Clone(tab.basis)
	grad := make([]float32, len(w))
	gen := rand.New(rand.NewPCG(228, 758))
	var opt adamState
	for e := 1; e <= readInt(2, 8); e++ {
		loss, hits := 0., 0
		for chunk := range slices.Chunk(gen.Perm(192), 8) {
			nBatch := 0
			clear(grad)
			for _, key := range chunk {
				z := &parts[key]
				b := len(z.ids)
				if b == 0 {
					continue
				}
				nBatch += b
				pred := make([]float32, b*laneWidth)
				score := make([]float32, b*rows)
				product(z.h, w, pred, b, laneWidth, d)
				product(pred, z.table, score, b, rows, laneWidth)
				for j, id := range z.ids {
					v := score[j*rows:][:rows]
					best := soft(v)
					if best == id {
						hits++
					}
					loss -= math.Log(float64(max(v[id], 1e-30)))
					v[id]--
				}
				product(score, z.trans, pred, b, laneWidth, rows)
				delta := make([]float32, len(grad))
				product(transposeN(pred, laneWidth), transposeN(z.h, d), delta, laneWidth, d, b)
				for j, x := range delta {
					grad[j] += x
				}
			}
			for j := range grad {
				grad[j] /= float32(nBatch)
			}
			opt.step(w, grad, .00012)
		}
		fmt.Printf("epoch=%d nll=%.4f train_top=%d/%d\n", e, loss/float64(n), hits, n)
		if e&(e-1) == 0 {
			assessWhite(fmt.Sprintf("tune%d", e), tab.basis, w, emb, ids, probe)
		}
	}
}
