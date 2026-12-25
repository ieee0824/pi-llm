//go:build qwenstudy

package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"math"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// Score an immutable export, not a threshold fitted on the evaluated rows.
// The score uses the Mac reference's dense Q4 hidden states, not the Pi's
// approximate reductions. This isolates candidate screening on fixed prefixes.
func frozenGuard() func([]float32) bool {
	margin := frozenMargin()
	return func(x []float32) bool { return margin(x) > 0 }
}
func frozenMargin() func([]float32) float32 {
	wire := read(studyDir + "/assets/risk.bin")
	if len(wire) != 72 {
		panic("wrong guard size")
	}
	var weights [18]float32
	for k := range weights {
		w := math.Float32frombits(q.LE.Uint32(wire[4*k:]))
		if math.IsNaN(float64(w)) || math.IsInf(float64(w), 0) {
			panic("nonfinite guard")
		}
		weights[k] = w
	}
	fmt.Printf("guard=%x threshold=%g\n", sha256.Sum256(wire), weights[17])
	return func(x []float32) float32 {
		score := weights[0]
		for j, k := range [...]int{0, 10, 13, 15, 16, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28} {
			score += x[k] * weights[j+1]
		}
		return score - weights[17]
	}
}

func frozenGate() []int {
	ids := freqCount(12, 6)
	var b []byte
	for i := range 6144 + 512 {
		k := i
		if i >= 6144 {
			k = 6144 + ((i-6144)*6967+42)%(len(ids)-6144)
		}
		b = q.LE.AppendUint32(b, uint32(ids[k]))
	}
	if !bytes.Equal(b, read(studyDir+"/assets/gate-6144.bin")) {
		panic("gate vs export")
	}
	fmt.Printf("gate=%x\n", sha256.Sum256(b))
	return ids
}

func finalStudy() {
	riskMode = true
	var extra []sample
	load(extendedShard(8), &extra)
	if len(extra) != 64 {
		panic("incomplete test shard")
	}
	emb := model()[q.Emb]
	for _, v := range []struct {
		name string
		ids  []int
		keep func([]float32) bool
	}{
		{"old", frequency(12), func(x []float32) bool { return oldSafety(x) >= 0 }},
		{"guard", frozenGate(), frozenGuard()},
	} {
		rows := guardData(emb, extra, v.ids, 6144)
		for _, start := range []int{0, 1} {
			n, off, miss, alt, affected, back, omitted := 0, 0, 0, 0, 0, 0, 0
			for _, s := range extra {
				lost := 0
				for _, r := range rows[off+start : off+s.Tail] {
					n++
					if r.miss1 {
						omitted++
					}
					if !v.keep(r.scores) {
						back++
						continue
					}
					if r.miss1 {
						lost++
					}
					if r.miss2 {
						alt++
					}
				}
				off += s.Tail
				miss += lost
				if lost != 0 {
					affected++
				}
			}
			if off != len(rows) {
				panic("final offsets")
			}
			fmt.Printf("gate=%s skip_first=%d prefixes=%d omitted=%d fallback=%d (%.3f%%) top1_miss=%d runner_changed=%d affected_questions=%d/%d\n", v.name, start, n, omitted, back, 100*float64(back)/float64(n), miss, alt, affected, len(extra))
		}
	}
}
