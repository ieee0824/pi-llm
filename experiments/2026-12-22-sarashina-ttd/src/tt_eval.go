//go:build sarafm && darwin && cgo

package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
)

type ttMeasured struct {
	rel, quant, ratio, kept, check float64
}

func ttLoad(w *weights, key string, m, k int) []float64 {
	data := make([]float64, m*k)
	total := 0
	w.chunks(key, m, k, func(t tile, vals []float32) {
		for i := range t.m {
			dst := data[(t.row+i)*k+t.col:]
			for j, v := range vals[i*t.k : (i+1)*t.k] {
				dst[j] = float64(v)
			}
		}
		total += t.m * t.k
	})
	require(total == len(data), "incomplete %s", key)
	return data
}

func ttMeasure(ref, quant *weights, key string, d ttShape) ttMeasured {
	m, k := len(d.offsets(true)), len(d.offsets(false))
	w := ttLoad(ref, key, m, k)
	original, qe := ttDifference(w, ttLoad(quant, key, m, k))
	chain, lost := d.decompose(w, 16)
	approx := chain.dense()
	_, err := ttDifference(w, approx)
	consistency := math.Abs(err-lost) / original
	require(consistency < 1e-9 && qe > 0, "SVD residual for %s: %.10g", key, consistency)
	var retained float64
	for _, z := range approx {
		retained += z * z
	}
	require(math.Abs(retained+err-original) < 1e-9*original, "energy mismatch for %s", key)
	// A deterministic probe checks the direct path against an explicitly
	// reconstructed matrix. No real prompts are used as reconstruction targets.
	x := make([]float64, k)
	for i := range x {
		x[i] = math.Sin(float64(i + 1))
	}
	y, mac := chain.apply(x)
	count := 0
	for _, g := range chain {
		count += len(g.data)
	}
	require(count == 22912 && mac == 962560, "work count")
	for i := range m {
		v := 0.
		for j, z := range approx[i*k : (i+1)*k] {
			v += z * x[j]
		}
		require(math.Abs(v-y[i]) < 1e-9*(1+math.Abs(v)), "contraction %s row %d", key, i)
	}
	return ttMeasured{math.Sqrt(err / original), math.Sqrt(qe / original), math.Sqrt(err / qe), retained / original, consistency}
}

func ttStats(name string, x []float64) {
	slices.Sort(x)
	n := len(x)
	fmt.Printf(" %s[min,median,max]=%.8f,%.8f,%.8f", name, x[0], (x[(n-1)/2]+x[n/2])/2, x[n-1])
}

func ttRun(args []string) {
	require(len(args) == 1, "mix ttd OUTPUT.csv")
	raw, coded := filepath.Join(root, source), path("iso-direct-vocab.sfm")
	for _, pair := range [][2]string{
		{raw, "3d886d5ba826134c408fee95666240ae2dc1372e944b7521c8448d4def08502f"},
		{coded, "a90703bfdb67aa5abd88c9e0cab3beb405bcbc897110a9ba4580aa2d4fdc9306"},
	} {
		f, e := os.Open(pair[0])
		check(e)
		require(fileHash(f) == pair[1], "wrong model %s", pair[0])
		check(f.Close())
		fmt.Println("checked", pair[0], pair[1])
	}
	w := openWeights(root, 0)
	defer w.file.Close()
	archive := quantized(coded, 0)
	defer archive.close()
	f, e := os.OpenFile(args[0], os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	check(e)
	_, e = fmt.Fprintln(f, "layer,projection,tt_relative_frobenius,sfm_relative_frobenius,tt_over_sfm,tt_retained_energy,residual_consistency")
	check(e)
	var results [4][]ttMeasured
	for l := range 24 {
		for j, key := range layerKeys(l)[4:] {
			dims := ttUp
			if j == 2 {
				dims = ttDown
			}
			v := ttMeasure(w, archive.w, key, dims)
			_, e = fmt.Fprintf(f, "%d,%s,%.10f,%.10f,%.10f,%.10f,%.4e\n", l, roles[4+j], v.rel, v.quant, v.ratio, v.kept, v.check)
			check(e)
			results[j] = append(results[j], v)
			results[3] = append(results[3], v)
		}
		fmt.Printf("layers=%d matrices=%d\n", l+1, len(results[3]))
	}
	check(f.Close())
	for i, rows := range results {
		fmt.Printf("%s n=%d", []string{"gate", "up", "down", "overall"}[i], len(rows))
		var rel, q, r, k []float64
		var delta float64
		for _, v := range rows {
			rel = append(rel, v.rel)
			q = append(q, v.quant)
			r = append(r, v.ratio)
			k = append(k, v.kept)
			delta = max(delta, v.check)
		}
		ttStats("TT", rel)
		ttStats("SFM", q)
		ttStats("ratio", r)
		ttStats("retained", k)
		fmt.Printf(" max_residual_delta=%.4e\n", delta)
	}
}
func init() { actions["ttd"] = ttRun }
