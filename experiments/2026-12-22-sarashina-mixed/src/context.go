//go:build sarafm

package main

import (
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// For a fixed upstream network, aggregate each tile j at width g. At each
// reference position, z_j = sum_j exp(candidate - teacher_logZ), and
// h_j = sum_j teacher_prob * (teacher_logit - candidate_logit).
// The exact KL is sum(h_j)+log(sum(z_j)). Tangent majorization of the
// log gives an additive upper bound at the current solution, allowing the
// same multiple-choice knapsack solver. Verify improvements with exact KL.
type partition struct {
	z, h []float64
}
type partitions []map[int]partition

func heads(ref dist, v int, table map[int][]float32) partitions {
	n := len(ref.logz)
	p := make(partitions, v/tileSize)
	for j := range p {
		p[j] = map[int]partition{}
		for g, y := range table {
			a := partition{make([]float64, n), make([]float64, n)}
			for i, z := range ref.logz {
				begin := i*v + j*tileSize
				for k := begin; k < begin+tileSize; k++ {
					a.z[i] += math.Exp(float64(y[k]) - z)
					a.h[i] += float64(ref.probs[k]) * (float64(ref.logits[k]) - float64(y[k]))
				}
			}
			p[j][g] = a
		}
	}
	return p
}
func (p partitions) evaluate(alloc plan, n int) (float64, []float64) {
	sum := make([]float64, n)
	total := 0.
	for j, options := range p {
		a := options[alloc.width(head, j)]
		require(len(a.z) == n, "head tile")
		for k, h := range a.h {
			sum[k] += a.z[k]
			total += h
		}
	}
	for _, v := range sum {
		total += math.Log(v)
	}
	return total / float64(n), sum
}
func (x partition) tangent(sum []float64) float64 {
	val := 0.
	for k, v := range x.z {
		val += x.h[k] + v/sum[k]
	}
	return val / float64(len(sum))
}

func contextPlan(lib library, base plan, limit int) plan {
	d := data("pairs.tsv")
	ref := openWeights(root, 0)
	defer ref.file.Close()
	ref.attention = ref.fast
	gold := teacher(ref.predict(d), ref.V)
	w := *lib[512].w
	w.attention = w.fast
	w.source = func(key string, m, k int, fn func(tile, []float32)) {
		for j, f := range lib[512].frames[key] {
			g := base.width(key, j)
			if f.g == 0 {
				g = 512
			}
			src := lib[g]
			fn(f.a, src.load(src.frames[key][j]))
		}
	}
	x := w.embeddings(d.Tokens)
	for l := range w.Layers {
		w.block(l, x, d.Begin)
	}
	outs := map[int][]float32{}
	for _, g := range choices {
		outs[g] = finish(lib[g].w, x, d)
	}
	p := heads(gold, w.V, outs)
	best := maps.Clone(base)
	n := len(d.Targets)
	kl, z := p.evaluate(best, n)
	available := limit - lib.size(base)
	for j := range p {
		available += lib.cost(head, j, base.width(head, j))
	}
	fmt.Printf("head-adjust cal_initial=%.9g budget=%d\n", kl, available)
	for trial := range 5 {
		ds := make([]decision, len(p))
		for j, opts := range p {
			minValue := math.Inf(1)
			for _, op := range opts {
				minValue = min(minValue, op.tangent(z))
			}
			ds[j] = candidates(lib, []string{head}, j, func(g int) float64 { return opts[g].tangent(z) - minValue })
		}
		v := maps.Clone(base)
		maps.Copy(v, choose(ds, available))
		next, sum := p.evaluate(v, n)
		require(lib.size(v) <= limit, "head budget")
		fmt.Printf("head-adjust trial=%d cal_kl=%.9g accept=%t\n", trial, next, next < kl-1e-10)
		if next >= kl-1e-10 {
			break
		}
		best, kl, z = v, next, sum
	}
	combined := make([]float32, n*w.V)
	for j := range p {
		y := outs[best.width(head, j)]
		for i := range n {
			start := i*w.V + j*tileSize
			copy(combined[start:start+tileSize], y[start:start+tileSize])
		}
	}
	checkKL, _ := gold.compare(combined, d.Targets)
	require(math.Abs(checkKL-kl) < 1e-8, "aggregation mismatch")
	return best
}
func deploymentFiles() []string {
	return []string{"tokenizer.model", "tokenizer_config.json", "special_tokens_map.json", "config.json", "generation_config.json", "LICENSE"}
}
func assetsBytes() int64 {
	var total int64
	for _, name := range deploymentFiles() {
		st, err := os.Stat(filepath.Join(root, name))
		check(err)
		total += st.Size()
	}
	return total
}
func init() {
	actions["small"] = func(names []string) {
		lib := sources()
		defer lib.close()
		t := readProbe()
		for _, name := range names {
			require(!strings.HasPrefix(name, "small-"), "invalid base")
			limit := budget - int(assetsBytes()) - tarReserve
			p := resolve(lib, t, name, limit)
			require(lib.size(p) <= limit, "budget including tokenizer")
			fmt.Printf("assets=%d reserve=%d model_plus_assets=%d\n", assetsBytes(), tarReserve, lib.size(p)+int(assetsBytes()))
			publish(lib, "small-"+name, p)
		}
	}
}
