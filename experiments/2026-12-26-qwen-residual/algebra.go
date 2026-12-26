//go:build qwf

package main

import (
	"fmatrix/lowbit"
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"os"
)

// Integer algebra check before applying the shared FP32 scale. There is
// no claim about separate floating-point accumulations, latency, or the
// memory used by this host-only unpack-and-test harness.
func init() { commands["dot"] = dotCheck }
func dotCheck(_ []string) {
	model := original()
	x := make([]int8, q.G)
	for i := range x {
		x[i] = int8((i*119+53)%255 - 127)
	}
	x[0] = -128
	x[1] = 127
	log, e := os.Create(path("dots.csv"))
	check(e)
	fmt.Fprintln(log, "matrix,bits,dot_products,nonzero_corrections,mismatches")
	var totals [2]int
	matrices := 0
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			continue
		}
		matrices++
		var counts [2]int
		blocks(model, t, func(row, m, k int, raw, sc []byte) {
			a := codes(raw, m, k)
			n := len(a) / q.G
			dot := func(integer []int8, width int) []int32 {
				mat, e := lowbit.PackLeft(integer, n, q.G, width)
				check(e)
				out := make([]int32, n)
				check(mat.MulVec(out, x))
				return out
			}
			ref := dot(a, 4)
			for bw := 2; bw <= 3; bw++ {
				bound := int8(1 << (bw - 1))
				hi := make([]int8, len(a))
				var low []int8
				if bw == 3 {
					low = make([]int8, len(a))
				}
				delta := make([]int32, n)
				for g := range n {
					var exact int32
					for j, v := range a[g*q.G:][:q.G] {
						ix := g*q.G + j
						base := min(bound-1, max(-bound, v))
						if bw == 2 {
							hi[ix] = base
						} else {
							// A signed two-bit plane plus a signed one-bit plane, c=2*h-l.
							hi[ix] = base >> 1
							low[ix] = -(base & 1)
						}
						if v != base {
							delta[g] += int32(v-base) * int32(x[j])
							counts[bw-2]++
						}
						exact += int32(v) * int32(x[j])
					}
					must(exact == ref[g], "incorrect dense int4 dot")
				}
				y := dot(hi, 2)
				if bw == 3 {
					z := dot(low, 1)
					for j := range y {
						y[j] = 2*y[j] - z[j]
					}
				}
				for j, r := range ref {
					must(r == y[j]+delta[j], "incorrect base+correction dot")
				}
				totals[bw-2] += n
			}
		})
		for i, n := range counts {
			_, e := fmt.Fprintf(log, "%s,%d,%d,%d,0\n", t.Key, i+2, t.Rows*t.Cols/q.G, n)
			check(e)
		}
	}
	check(log.Close())
	must(matrices == 169 && totals == [2]int{q.Weights / q.G, q.Weights / q.G}, "incomplete coverage")
	fmt.Printf("FMatrix integer dot check: %d matrices, 2bit %d, 3bit %d, zero mismatches, synthetic 32-wide int8 input\n", matrices, totals[0], totals[1])
}
