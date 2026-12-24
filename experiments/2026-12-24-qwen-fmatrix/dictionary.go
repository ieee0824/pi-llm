//go:build qwf

package main

import (
	"fmatrix"
	"fmt"
	"slices"
	"time"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

type dictCount struct {
	Chunks, Accepted, Payload, Refs, Corrections, Packed16, Rows int
}
type dictSummary struct {
	Compress, Patch                                      dictCount
	Columns, DuplicateColumns, DuplicateNonzero, Entries int
}

func checkDictionary(b []byte) {
	start := time.Now()
	var agg dictSummary
	byMatrix := map[string]dictSummary{}
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			continue
		}
		cols := make([]byte, t.Rows*t.Cols)
		var one dictSummary
		blocks(b, t, func(first, m, k int, raw, sc []byte) {
			a := codes(raw, m, k)
			w := make([]float32, len(a))
			x := make([]float32, k)
			for j := range x {
				x[j] = float32((j*37+17*first+7)%127 - 63)
			}
			want := make([]float32, m)
			for r := range m {
				for j, v := range a[r*k:][:k] {
					w[r*k+j] = float32(v)
					cols[j*t.Rows+first+r] = byte(v)
					want[r] += float32(v) * x[j]
				}
			}
			for method, build := range []func([]float32, int, int, int) *fmatrix.Dictionary{fmatrix.Compress, fmatrix.Patch} {
				d := build(w, m, k, 32)
				out := make([]float32, m)
				d.Mul(out, x, 1)
				must(slices.Equal(want, out), "dictionary product "+t.Key)
				_, refs, fix := d.ProductsPerColumn()
				packedSize := 0
				if method == 1 && d.Groups() > 0 {
					if p, ok := d.PackPatch16(x, 1); ok {
						packedSize = p.LeftBytes()
						clear(out)
						var work fmatrix.DictionaryWorkspace
						work.MulPatch16(out, p)
						must(slices.Equal(out, want), "packed correction product")
					}
				}
				for _, z := range []*dictSummary{&agg, &one} {
					row := &z.Compress
					if method == 1 {
						row = &z.Patch
					}
					row.Chunks++
					row.Payload += d.Bytes()
					if d.Groups() > 0 {
						row.Accepted++
					}
					row.Refs += refs
					row.Corrections += fix
					row.Packed16 += packedSize
					row.Rows += m
				}
			}
		})
		seen := map[string]bool{}
		zero := string(make([]byte, t.Rows))
		one.Columns = t.Cols
		one.Entries = t.Rows * t.Cols
		for j := range t.Cols {
			k := string(cols[j*t.Rows:][:t.Rows])
			if seen[k] {
				one.DuplicateColumns++
				if k != zero {
					one.DuplicateNonzero++
				}
			}
			seen[k] = true
		}
		agg.Columns += one.Columns
		agg.DuplicateColumns += one.DuplicateColumns
		agg.DuplicateNonzero += one.DuplicateNonzero
		agg.Entries += one.Entries
		byMatrix[t.Key] = one
	}
	must(len(byMatrix) == 169 && agg.Entries == q.Weights, "missing dictionary inputs")
	save("dictionary.json", struct {
		Total    dictSummary
		Matrices map[string]dictSummary
	}{agg, byMatrix})
	fmt.Printf("Compress %+v Patch %+v\n", agg.Compress, agg.Patch)
	fmt.Printf("%d entries, %d columns, %d duplicates (%d nonzero), %v\n", agg.Entries, agg.Columns, agg.DuplicateColumns, agg.DuplicateNonzero, time.Since(start))
}
