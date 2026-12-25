//go:build qwact

package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

const mainWidth = 4608

type policy struct {
	width, block, divisor int
	maxPair               bool
}
type unit struct {
	salience float64
	start    int
}

func (p policy) apply(x []float32, norms []float64) {
	if len(x)%q.F != 0 || len(norms) != q.F {
		panic("FFN dimensions")
	}
	units := make([]unit, mainWidth/p.block)
	for len(x) > 0 {
		n := min(p.width, len(x)/q.F)
		active := x[:n*q.F]
		x = x[n*q.F:]
		for i := range units {
			u := unit{start: i * p.block}
			for a := range n {
				var score float64
				for j := u.start; j < u.start+p.block; j++ {
					y := float64(active[a*q.F+j])
					score += y * y * norms[j]
				}
				if p.maxPair {
					u.salience = max(u.salience, score)
				} else {
					u.salience += score
				}
			}
			units[i] = u
		}
		slices.SortFunc(units, func(a, b unit) int {
			if d := cmp.Compare(a.salience, b.salience); d != 0 {
				return d
			}
			return a.start - b.start
		})
		for _, u := range units[:len(units)/p.divisor] {
			for v := range n {
				clear(active[v*q.F+u.start:][:p.block])
			}
		}
	}
}

func sparsity(model q.Model) {
	norms := make(map[string][]float64)
	for l := range q.L {
		name := q.Layer(l, "mlp.down_proj.weight")
		w := model[name]
		if len(w) != q.F*q.D {
			panic(name)
		}
		den := make([]float64, q.F)
		for i, v := range w {
			den[i%q.F] += float64(v) * float64(v)
		}
		norms[name] = den
	}
	variants := []policy{{}}
	names := []string{"base"}
	for _, size := range []int{32, 1} {
		for _, n := range []int{1, 2} {
			for _, d := range []int{2, 4, 8, 16} {
				if size == 1 && d > 4 {
					continue
				}
				names = append(names, fmt.Sprintf("n%d/block%d/drop1of%d", n, size, d))
				variants = append(variants, policy{n, size, d, false})
			}
		}
	}
	variants = append(variants, policy{2, 32, 2, true})
	names = append(names, "n2/block32/drop1of2/max")
	// Tail columns are outside the candidate set. Check all masks on
	// all-ones rows to ensure exact cardinality, including an odd end.
	for _, p := range variants[1:] {
		x := make([]float32, 3*q.F)
		for i := range x {
			x[i] = 1
		}
		p.apply(x, make([]float64, q.F))
		for a := range 3 {
			for j, v := range x[a*q.F:][:q.F] {
				if (v == 0) != (j < mainWidth/p.divisor) {
					panic("mask")
				}
			}
		}
	}
	total := make([]result, len(names))
	for _, file := range []string{base + "trio-pair.log", base + "trio-prior.log", base + "trio-long.log", old + "trio-cross.log"} {
		local := make([]result, len(names))
		for _, tr := range traces(file) {
			n := len(tr.output) - 1
			ref := make([]row, n)
			ids := slices.Concat(tr.input, tr.output[:n])
			for i, p := range variants {
				net := reference{m: model}
				calls := 0
				net.observe = func(name string, x []float32, k int) {
					if !strings.HasSuffix(name, "mlp.down_proj.weight") {
						return
					}
					if k != q.F || len(x) != len(ids)*k {
						panic("shape")
					}
					calls++
					if i != 0 {
						p.apply(x[len(tr.input)*k:], norms[name])
					}
				}
				y := net.forward(ids, n)
				if calls != q.L {
					panic("missing layer")
				}
				for j := range n {
					item := stats(y[j*q.V:][:ntext], tr.output[j+1])
					if i == 0 {
						ref[j] = item
					}
					local[i].add(ref[j], item, tr.output[j+1])
					total[i].add(ref[j], item, tr.output[j+1])
				}
			}
		}
		fmt.Println(file)
		show(names, local)
	}
	if total[0].n != 1082 {
		panic("size")
	}
	fmt.Println("combined")
	show(names, total)
}
