//go:build sarafm

package main

import (
	"fmatrix"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Distinguish the library's FP32 dictionary (with dense fallback) from
// compact Q4 storage. Integer dots are exact in FP32 for this input range.
// A single nonzero input avoids reduction error for the BF16 control.
func dictionary(dir string) {
	s := openModel(dir)
	defer s.file.Close()
	path := filepath.Join(dir, "dictionary.csv")
	f, err := os.Create(path + ".part")
	check(err)
	fmt.Fprintln(f, "tensor,row,col,m,k,input,method,groups,dictionary_rows,bytes,basis,refs,corrections,packed16_left,outputs_checked")
	start := time.Now()
	var tiles, matrices, total int
	for _, t := range s.tensors {
		if len(t.Shape) == 1 {
			continue
		}
		raw := s.load(t)
		for a := range t.tiles {
			w := a.weights(raw, t.Shape[1])
			m, k := a.m, a.k
			for _, input := range []string{"bf16", "q4"} {
				x := make([]float32, k)
				if input == "bf16" {
					x[(a.row+17*tiles+13)%k] = 1
				} else {
					p, ok := fmatrix.PackProjection(w, m, k, fmatrix.Q4Pair32)
					require(ok, "q4 %s", t.Name)
					q := p.AppendTo(nil)
					for i := range m {
						for j := range k {
							w[i*k+j] = float32(int(nibble(q, pairIndex(i, j, k))) - 8)
						}
					}
					for j := range x {
						x[j] = float32((j*37+17*tiles)%127 - 63)
					}
				}
				gold := make([]float64, m)
				for i, v := range w {
					gold[i/k] += float64(v) * float64(x[i%k])
				}
				for _, method := range []string{"compress", "patch"} {
					build := fmatrix.Compress
					if method == "patch" {
						build = fmatrix.Patch
					}
					d := build(w, m, k, 32)
					c := make([]float32, m)
					d.Mul(c, x, 1)
					for i, v := range c {
						require(float64(v) == gold[i], "%s %s %s [%d] got %g want %g", t.Name, input, method, i, v, gold[i])
					}
					basis, refs, corrections := d.ProductsPerColumn()
					packed := 0
					if method == "patch" && d.Groups() > 0 {
						if p, ok := d.PackPatch16(x, 1); ok {
							packed = p.LeftBytes()
							clear(c)
							var work fmatrix.DictionaryWorkspace
							work.MulPatch16(c, p)
							for i, v := range c {
								require(float64(v) == gold[i], "patch16 mismatch %s", t.Name)
							}
						}
					}
					_, err := fmt.Fprintf(f, "%s,%d,%d,%d,%d,%s,%s,%d,%d,%d,%d,%d,%d,%d,%d\n", t.Name, a.row, a.col, m, k, input, method, d.Groups(), d.Rows(), d.Bytes(), basis, refs, corrections, packed, m)
					check(err)
				}
			}
			tiles++
			total += len(w)
			if tiles%10 == 0 {
				fmt.Printf("%s %s tiles=%d entries=%d elapsed=%.1fs\n", dir, t.Name, tiles, total, time.Since(start).Seconds())
			}
		}
		matrices++
	}
	check(f.Close())
	check(os.Rename(path+".part", path))
	fmt.Printf("%s dictionary done matrices=%d tiles=%d entries=%d elapsed=%.1fs\n", dir, matrices, tiles, total, time.Since(start).Seconds())
}
