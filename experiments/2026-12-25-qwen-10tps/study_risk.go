//go:build qwenstudy

package main

import (
	"crypto/sha256"
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"math"
	"os"
	"slices"
)

var riskMode bool

type riskFit struct {
	Use []int
	W   []float64
}

func (f riskFit) score(x []float32) float64 {
	s := f.W[0]
	for j, k := range f.Use {
		s += f.W[j+1] * float64(x[k])
	}
	return s
}

// Newton iterations on the ordinary regularized logistic likelihood,
// response=1 for an omitted top-1 ID. Only training examples enter here.
func fitRisk(train []screenDatum, use []int, penalty float64) riskFit {
	return weightedRisk(train, use, penalty, 1)
}
func weightedRisk(train []screenDatum, use []int, penalty, cost float64) riskFit {
	n := len(use) + 1
	f := riskFit{slices.Clone(use), make([]float64, n)}
	v := make([]float64, n)
	v[0] = 1
	for step := 0; step < 24; step++ {
		h := make([][]float64, n)
		g := make([]float64, n)
		for i := range n {
			h[i] = make([]float64, n)
			if i > 0 {
				h[i][i] = penalty
				g[i] = f.W[i] * penalty
			}
		}
		for _, r := range train {
			w := f.score(r.scores)
			p := 1 / (1 + math.Exp(-w))
			delta := p
			weight := 1.
			if r.miss1 {
				delta--
				weight = cost
			}
			for i, k := range use {
				v[i+1] = float64(r.scores[k])
			}
			for i, z := range v {
				g[i] += weight * delta * z
				b := weight * p * (1 - p) * z
				for j := 0; j <= i; j++ {
					h[i][j] += b * v[j]
				}
			}
		}

		solveSPD(h, g)
		maxDiff := 0.
		if cost != 1 {
			step := 1.
			for _, v := range g {
				step = max(step, math.Abs(v)/8)
			}
			for i := range g {
				g[i] /= step
			}
		}
		for i := range n {
			f.W[i] -= g[i]
			maxDiff = max(maxDiff, math.Abs(g[i]))
		}
		if maxDiff < 1e-8 {
			break
		}
	}
	return f
}
func oldSafety(x []float32) float64 {
	return float64(max(x[0]-24.1, (x[3]-10.5)*2, x[6]-9.5, x[8]-16.25))
}

func riskStudy() {
	riskMode = true
	var dev, valid []sample
	load("dev", &dev)
	load(shard(12), &valid)
	extra, base := readInt(2, 0), readInt(3, 6144)
	if extra < 0 || extra > 6 || base < 6144 || base > 12288 || base%128 != 0 {
		panic("bad frequency settings")
	}
	ids := freqCount(12, extra)
	fmt.Printf("extra=%d base=%d\n", extra, base)
	var wire []byte
	for j := 0; j < base+512; j++ {
		k := j
		if j >= base {
			k = base + ((j-base)*6967+42)%(len(ids)-base)
		}
		wire = q.LE.AppendUint32(wire, uint32(ids[k]))
	}
	name := fmt.Sprintf("%s/risk-%d-%d.bin", work, extra, base)
	check(os.WriteFile(name, wire, 0644))
	fmt.Printf("gate=%s sha=%x\n", name, sha256.Sum256(wire))
	emb := model()[q.Emb]
	var groups [][]screenDatum
	for _, g := range [][]sample{dev[:2], dev[2:5], dev[5:6], dev[6:], valid} {
		groups = append(groups, guardData(emb, g, ids, base))
	}
	var train, val []screenDatum
	for i := range 8 {
		var set []sample
		load(extendedShard(i), &set)
		rows := guardData(emb, set, ids, base)
		if i < 6 {
			train = append(train, rows...)
		} else {
			val = append(val, rows...)
		}
	}
	groups = append(groups, train, val)
	finish := len(os.Args) > 4 && os.Args[4] == "final"
	if finish {
		var set []sample
		load(extendedShard(8), &set)
		groups = append(groups, guardData(emb, set, ids, base))
	}
	fmt.Println("groups: C+Go, prior, LRU, code, teacher12, extended 0-5, extended 6-7, [extended 8 only on final]")
	show := func(tag string, score func([]float32) float64, t float64) {
		fmt.Printf("%s cutoff=%.4f fallback_percent/miss1/changed_runner", tag, t)
		for _, set := range groups {
			back, lost, alt := 0, 0, 0
			for _, r := range set {
				if score(r.scores) < t {
					back++
				} else if r.miss1 {
					lost++
				} else if r.miss2 {
					alt++
				}
			}
			fmt.Printf(" %.2f/%d/%d", 100*float64(back)/float64(len(set)), lost, alt)
		}
		fmt.Println()
	}

	for i, set := range groups {
		m := 0
		for _, r := range set {
			if r.miss1 {
				m++
			}
		}
		fmt.Printf("set=%d omitted=%d/%d\n", i, m, len(set))
	}
	show("initial", oldSafety, 0)
	for _, s := range []float64{0.5, 1, 1.5, 2, 3} {
		show("stricter", oldSafety, s)
	}
	if base != 6144 || extra != 0 {
		return
	}
	for t, use := range [][]int{
		{0, 3, 6, 8, 10, 11, 12, 13, 14},
		{0, 3, 6, 8, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29},
		{0, 10, 11, 13, 15, 16, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28},
	} {
		for _, p := range []float64{1, 30} {
			f := fitRisk(train, use, p)
			score := func(x []float32) float64 { return -f.score(x) }
			fmt.Printf("t=%d l2=%.0f use=%v w=%v\n", t, p, use, f.W)
			worst := -1e6
			for _, set := range groups[:7] {
				for _, r := range set {
					if r.miss1 {
						worst = max(worst, score(r.scores))
					}
				}
			}
			for _, v := range []float64{0, 1, 2, -1, -2} {
				show(fmt.Sprintf("t%d-p%.0f", t, p), score, worst+.0001+v)
			}
		}
	}
}

// In-place Cholesky solve. Only the lower triangle is required.
func solveSPD(h [][]float64, g []float64) {
	n := len(g)
	for i := range n {
		for j := 0; j <= i; j++ {
			s := h[i][j]
			for k := 0; k < j; k++ {
				s -= h[i][k] * h[j][k]
			}
			if i == j {
				if !(s > 0) {
					panic("Hessian")
				}
				h[i][j] = math.Sqrt(s)
			} else {
				h[i][j] = s / h[j][j]
			}
		}
		for j := 0; j < i; j++ {
			g[i] -= h[i][j] * g[j]
		}
		g[i] /= h[i][i]
	}
	for i := n - 1; i >= 0; i-- {
		for j := i + 1; j < n; j++ {
			g[i] -= h[j][i] * g[j]
		}
		g[i] /= h[i][i]
	}
}
