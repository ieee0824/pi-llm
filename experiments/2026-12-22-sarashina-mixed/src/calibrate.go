//go:build sarafm

package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"time"
)

func data(file string) dataset {
	return prompts(filepath.Join(oldData, file), tokenizer(filepath.Join(root, "tokenizer.model")))
}

type dist struct {
	logits []float32
	probs  []float32
	logz   []float64
	v      int
}

func normalize(row []float32) (int, float64) {
	best := 0
	for j, u := range row {
		if u > row[best] {
			best = j
		}
	}
	mx := float64(row[best])
	den := 0.0
	for _, u := range row {
		den += math.Exp(float64(u) - mx)
	}
	return best, mx + math.Log(den)
}
func teacher(y []float32, v int) dist {
	d := dist{y, make([]float32, len(y)), make([]float64, len(y)/v), v}
	for i := range d.logz {
		row := y[i*v : (i+1)*v]
		_, z := normalize(row)
		d.logz[i] = z
		for j, x := range row {
			d.probs[i*v+j] = float32(math.Exp(float64(x) - z))
		}
	}
	return d
}
func (d dist) row(i int, x []float32) (int, float64, float64) {
	start := i * d.v
	best, z := normalize(x)
	v := 0.0
	p := d.probs[start : start+d.v]
	b := d.logits[start : start+d.v]
	for j, y := range x {
		v += float64(p[j]) * (float64(b[j]) - float64(y))
	}
	kl := v + z - d.logz[i]
	require(kl >= -1e-5 && !math.IsInf(kl, 0), "bad KL %g", kl)
	return best, z, max(0, kl)
}
func (d dist) compare(y []float32, answers []int) (float64, float64) {
	kl, ce := 0., 0.
	for i, target := range answers {
		r := y[i*d.v : (i+1)*d.v]
		_, z, v := d.row(i, r)
		ce += z - float64(r[target])
		kl += v
	}
	return kl / float64(len(answers)), ce / float64(len(answers))
}
func finish(w *weights, x []float32, d dataset) []float32 {
	z := make([]float32, len(d.Positions)*w.D)
	for i, j := range d.Positions {
		copy(z[i*w.D:(i+1)*w.D], x[j*w.D:])
	}
	return w.linear(head, w.norm("model.norm", z), w.D, w.V)
}
func energy(a, b []float32) float64 {
	sum := 0.
	for j, x := range a {
		d := float64(x) - float64(b[j])
		sum += d * d
	}
	return sum
}

type calibration struct {
	clear  *weights
	memo   cache
	d      dataset
	states [][]float32
	target dist
}

func calibrator(d dataset) calibration {
	w := openWeights(root, 0)
	defer w.file.Close()
	ref, memo := resident(w)
	ref.attention = ref.fast
	states := [][]float32{ref.embeddings(d.Tokens)}
	for i := range ref.Layers {
		s := slices.Clone(states[i])
		ref.block(i, s, d.Begin)
		states = append(states, s)
	}
	logits := finish(ref, states[ref.Layers], d)
	gold := teacher(logits, ref.V)
	_, nll := gold.compare(logits, d.Targets)
	fmt.Printf("BF16 NLL=%.8f positions=%d targets=%d\n", nll, len(d.Tokens), len(d.Targets))
	return calibration{ref, memo, d, states, gold}
}
func (c calibration) perturb(layer int, over cache) (*weights, []float32, float64) {
	w := *c.clear
	w.source = func(name string, m, k int, fn func(tile, []float32)) {
		if _, ok := over[name]; ok {
			over.source(name, m, k, fn)
		} else {
			c.memo.source(name, m, k, fn)
		}
	}
	if layer == 24 {
		return &w, c.states[24], 0
	}
	var h []float32
	if layer < 0 {
		h = w.embeddings(c.d.Tokens)
	} else {
		h = slices.Clone(c.states[layer])
		w.block(layer, h, c.d.Begin)
	}
	return &w, h, energy(h, c.states[layer+1])
}
func (c calibration) after(w *weights, layer int, x []float32) (float64, float64) {
	for i := layer + 1; i < w.Layers; i++ {
		w.block(i, x, c.d.Begin)
	}
	return c.target.compare(finish(w, x, c.d), c.d.Targets)
}
func probe() {
	lib := sources()
	defer lib.close()
	st := time.Now()
	c := calibrator(data("pairs.tsv"))
	p := path("probe.csv")
	f, e := os.Create(p + ".part")
	check(e)
	fmt.Fprintln(f, "layer,group,bytes,kl,nll,block_error,weight_error,q,k,v,o,gate,up,down")
	for l := -1; l <= 24; l++ {
		keys := layerKeys(l)
		for _, g := range choices {
			over := cache{}
			size := 0
			weightErr := 0.0
			for _, key := range keys {
				over.capture(lib[g].w, key)
				for j, item := range over[key] {
					weightErr += energy(item.data, c.memo[key][j].data)
				}
				size += lib.cost(key, -1, g)
			}
			w, h, local := c.perturb(l, over)
			kl, nll := c.after(w, l, h)
			row := fmt.Sprintf("%d,%d,%d,%.12g,%.12g,%.12g,%.12g", l, g, size, kl, nll, local, weightErr)
			var change [7]float64
			if len(keys) == 7 {
				for j, key := range keys {
					_, _, change[j] = c.perturb(l, cache{key: over[key]})
				}
			}
			for _, v := range change {
				row += fmt.Sprintf(",%.12g", v)
			}
			_, e := fmt.Fprintln(f, row)
			check(e)
		}
		check(f.Sync())
		fmt.Printf("probed layer=%d elapsed=%.1fs\n", l, time.Since(st).Seconds())
	}
	check(f.Close())
	check(os.Rename(p+".part", p))
}
func init() { actions["probe"] = func(_ []string) { probe() } }
