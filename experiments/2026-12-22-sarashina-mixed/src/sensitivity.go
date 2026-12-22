//go:build sarafm

package main

import (
	"fmt"
	"math"
	"os"
	"slices"
	"time"
)

func matrixProbe() {
	t := time.Now()
	q := quantized(canonicalPath(512), 512)
	defer q.close()
	c := calibrator(data("pairs.tsv"))
	p := path("projection.csv")
	f, err := os.Create(p + ".part")
	check(err)
	fmt.Fprintln(f, "layer,role,group,kl,nll,local")
	for l := 23; l >= 0; l-- {
		for j, key := range layerKeys(l) {
			o := cache{}
			o.capture(q.w, key)
			w, x, local := c.perturb(l, o)
			kl, nll := c.after(w, l, x)
			_, e := fmt.Fprintf(f, "%d,%d,512,%.12g,%.12g,%.12g\n", l, j, kl, nll, local)
			check(e)
		}
		fmt.Printf("projection layer=%d elapsed=%.1fs\n", l, time.Since(t).Seconds())
		check(f.Sync())
	}
	check(f.Close())
	check(os.Rename(p+".part", p))
}

var directScores [24][7]float64

func readMatrixProbe() {
	rows := csvRows(path("projection.csv"))
	require(len(rows) == 168, "incomplete matrix probe")
	for _, r := range rows {
		directScores[iOf(r[0])][iOf(r[1])] = fOf(r[3])
	}
}
func matrixCost(kind string, l, j, g int, slope, common float64) float64 {
	// At g=512 the individual costs are measured end-to-end. Use the
	// single-layer change in activations as a proxy for the other widths.
	slope = min(8., max(0.05, slope))
	if kind == "smoothed" {
		slope = math.Sqrt(slope * common)
	}
	return directScores[l][j] * slope
}

func vocabProbe() {
	lib := sources()
	defer lib.close()
	d := data("pairs.tsv")
	w := openWeights(root, 0)
	defer w.file.Close()
	w.attention = w.fast
	base := w.embeddings(d.Tokens)
	state := slices.Clone(base)
	for l := range w.Layers {
		w.block(l, state, d.Begin)
	}
	v := w.V
	ref := teacher(finish(w, state, d), v)
	count := w.V / tileSize
	require(count*tileSize == v, "vocab tail")
	p := path("vocab.csv")
	f, e := os.Create(p + ".part")
	check(e)
	fmt.Fprintln(f, "group,tile,occurrences,relative_embedding_error,output_kl")
	for _, g := range choices {
		b := lib[g].w
		test := b.embeddings(d.Tokens)
		out := finish(b, state, d)
		seen := make([]int, count)
		embErr, headKL := make([]float64, count), make([]float64, count)
		for i, id := range d.Tokens {
			j := id / tileSize
			seen[j]++
			a1 := base[i*w.D : (i+1)*w.D]
			a2 := test[i*w.D : (i+1)*w.D]
			norm := 0.
			for _, x := range a1 {
				norm += float64(x) * float64(x)
			}
			embErr[j] += energy(a1, a2) / max(norm, 1e-12)
		}
		// Exact KL for replacing a vocabulary tile alone. Outside the tile
		// logits stay unchanged but the softmax normalizer still changes.
		for i, z := range ref.logz {
			for j := range count {
				shift, mean := 0., 0.
				for pos := i*v + j*tileSize; pos < i*v+(j+1)*tileSize; pos++ {
					x, y := float64(ref.logits[pos]), float64(out[pos])
					p := math.Exp(x - z)
					shift += math.Exp(y-z) - p
					mean += p * (y - x)
				}
				headKL[j] += max(0., math.Log1p(shift)-mean)
			}
		}
		for j := range count {
			_, err := fmt.Fprintf(f, "%d,%d,%d,%.12g,%.12g\n", g, j, seen[j], embErr[j], headKL[j]/float64(len(d.Targets)))
			check(err)
		}
		check(f.Sync())
		fmt.Printf("vocab g=%d checked\n", g)
	}
	check(f.Close())
	check(os.Rename(p+".part", p))
}
func vocabOptions(lib library, t scoreSet, l int) []decision {
	key := layerKeys(l)[0]
	num := len(lib[512].frames[key])
	share := map[int]float64{}
	scores := map[[2]int]float64{}
	for _, r := range csvRows(path("vocab.csv")) {
		g, j := iOf(r[0]), iOf(r[1])
		loss := fOf(r[3])
		if key == head {
			loss = fOf(r[4])
		}
		share[g] += loss
		scores[[2]int{g, j}] = loss
	}
	var units []decision
	for j := range num {
		units = append(units, candidates(lib, []string{key}, j, func(g int) float64 {
			// Prior mass for unseen tokens. No data from validation or test here.
			r := scores[[2]int{g, j}] / max(share[g], 1e-18)
			return t[[2]int{l, g}][0] * (.9*r + .1/float64(num))
		}))
	}
	return units
}
func init() {
	actions["projection"] = func(_ []string) { matrixProbe() }
	actions["vocab"] = func(_ []string) { vocabProbe() }
}
