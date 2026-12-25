//go:build ffngate

// Sensitivity of an idealized RoShift-style correction. Selecting a raw
// sample lets the original forward() compute its SiLU bit-for-bit. This
// does not measure a folded matrix or remove any MACs on the host.
package main

import (
	"cmp"
	"encoding/gob"
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"math"
	"os"
	"slices"
)

type center struct{ value, raw float32 }
type centers [q.L][mainRows]center

func silu(x float32) float32 { return x / float32(1+math.Exp(-float64(x))) }
func calibrate(m q.Model, dev []trace) *centers {
	var raw [q.L][]float32
	total := 0
	for i := range 4 {
		f, e := os.Open(fmt.Sprintf("build/qwen-10tps/route-%03d.gob", i))
		if e != nil {
			panic(e)
		}
		var examples []struct {
			IDs  []int
			Tail int
		}
		if err := gob.NewDecoder(f).Decode(&examples); err != nil {
			panic(err)
		}
		if err := f.Close(); err != nil {
			panic(err)
		}
		used := 0
		for id, ex := range examples {
			if ex.Tail <= 0 || ex.Tail >= len(ex.IDs) {
				panic("calibration split")
			}
			prompt := ex.IDs[:len(ex.IDs)-ex.Tail]
			if slices.ContainsFunc(dev, func(tr trace) bool {
				return slices.Equal(prompt, tr.input) || len(ex.IDs) >= len(tr.input) && slices.Equal(ex.IDs[:len(tr.input)], tr.input)
			}) {
				continue
			}
			n := min(ex.Tail, 32)
			layers := 0
			chooseFF = func(l int, x []float32) {
				if l != layers || len(x) != len(ex.IDs)*q.F {
					panic("calibration trace")
				}
				for j := len(ex.IDs) - n; j < len(ex.IDs); j++ {
					raw[l] = append(raw[l], x[j*q.F:j*q.F+mainRows]...)
				}
				layers++
			}
			ref := reference{m: m}
			ref.forward(ex.IDs, 1)
			if layers != q.L {
				panic("layers")
			}
			fmt.Fprintf(os.Stderr, "shard=%d index=%d positions=%d\n", i, id, n)
			used++
			total += n
			if used == 4 {
				break
			}
		}
		if used != 4 {
			panic("insufficient calibration data")
		}
	}
	chooseFF = nil
	c := new(centers)
	samples := make([]center, total)
	for l := range q.L {
		if len(raw[l]) != total*mainRows {
			panic("sample count")
		}
		for j := range mainRows {
			for a := range total {
				v := raw[l][a*mainRows+j]
				samples[a] = center{silu(v), v}
			}
			slices.SortFunc(samples, func(x, y center) int {
				if d := cmp.Compare(x.value, y.value); d != 0 {
					return d
				}
				return cmp.Compare(x.raw, y.raw)
			})
			center := samples[(total-1)/2]
			if !(-math.MaxFloat32 <= center.value && center.value <= math.MaxFloat32) || silu(center.raw) != center.value {
				panic("invalid median")
			}
			c[l][j] = center
		}
		raw[l] = nil
	}
	fmt.Fprintf(os.Stderr, "sequences=16 positions=%d channels=%d\n", total, q.L*mainRows)
	return c
}
