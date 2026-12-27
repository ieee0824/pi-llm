//go:build ffnbound

package main

import (
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
)

func main() {
	b, e := q.CheckFile("build/qwen/boot/model.sfm", "a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf")
	if e != nil {
		panic(e)
	}
	m, e := q.Expand(b)
	if e != nil {
		panic(e)
	}
	fmt.Println("columns\tzero_rows\tmax_simultaneous_rows\tfixed_groups\tfree_groups\tall_groups")
	for _, k := range []int{1, 8, 32} {
		zero, peak, fixed, free := 0, 0, 0, 0
		for l := range q.L {
			w := m[q.Layer(l, "mlp.down_proj.weight")]
			per := make([]int, q.F/k)
			group := make([]int, q.F/k)
			for i := range q.D {
				for j := range per {
					if i%16 == 0 {
						group[j] = 0
					}
					all := true
					for _, v := range w[i*q.F+j*k:][:k] {
						if v != 0 {
							all = false
							break
						}
					}
					if all {
						zero++
						per[j]++
						group[j]++
					}
					if group[j] == 16 {
						fixed++
					}
				}
			}
			for _, n := range per {
				free += n / 16
				peak = max(peak, n)
			}
		}
		if fixed > free || (k == 1 && fixed != 58) || (k > 1 && fixed != 0) {
			panic("inconsistent bound")
		}
		fmt.Printf("%d\t%d\t%d\t%d\t%d\t%d\n", k, zero, peak, fixed, free, q.D/16*q.F/k*q.L)
	}
}
