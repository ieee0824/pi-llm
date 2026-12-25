//go:build qwact

// Fixed groups, shared masks and a constant-input affine correction. This
// is a sensitivity study. All weights are still multiplied on the Mac.
package main

import (
	"cmp"
	"encoding/gob"
	"fmt"
	"os"
	"slices"
	"strings"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

type columnInfo struct {
	norm, sum []float64
	base      []float32
	count     int
}

func columnKeys(s string) bool {
	return strings.HasSuffix(s, "mlp.gate_proj.weight") || strings.HasSuffix(s, "mlp.down_proj.weight")
}

func columnTrain(model q.Model) map[string]*columnInfo {
	byKey := make(map[string]*columnInfo)
	for l := range q.L {
		for _, part := range []string{"gate", "down"} {
			name := q.Layer(l, "mlp."+part+"_proj.weight")
			k, m := q.D, q.F
			keys := []string{name}
			if part == "down" {
				k, m = m, k
			} else {
				keys = append(keys, q.Layer(l, "mlp.up_proj.weight"))
			}
			v := &columnInfo{norm: make([]float64, k), sum: make([]float64, k), base: make([]float32, k)}
			for _, key := range keys {
				w := model[key]
				if len(w) != k*m {
					panic(key)
				}
				for i, x := range w {
					v.norm[i%k] += float64(x) * float64(x)
				}
			}
			byKey[name] = v
		}
	}
	// Only four answers per training shard. Never read any confirmation file.
	for i := range 4 {
		f, err := os.Open(fmt.Sprintf("build/qwen-10tps/route-%03d.gob", i))
		if err != nil {
			panic(err)
		}
		var rows []struct {
			IDs  []int
			Tail int
		}
		if err := gob.NewDecoder(f).Decode(&rows); err != nil {
			panic(err)
		}
		if err := f.Close(); err != nil {
			panic(err)
		}
		for _, r := range rows[:4] {
			prompt := len(r.IDs) - r.Tail
			net := reference{m: model}
			net.observe = func(name string, x []float32, k int) {
				if v := byKey[name]; v != nil {
					if k != len(v.norm) || len(x) != len(r.IDs)*k {
						panic("calibration")
					}
					for j, y := range x[prompt*k:] {
						v.sum[j%k] += float64(y)
					}
					v.count += r.Tail
				}
			}
			net.forward(r.IDs, 1)
		}
	}
	for _, v := range byKey {
		if v.count == 0 {
			panic("calibration empty")
		}
		for j, s := range v.sum {
			v.base[j] = float32(s / float64(v.count))
		}
	}
	fmt.Printf("calibration answers=16 tokens=%d\n", byKey[q.Layer(0, "mlp.down_proj.weight")].count)
	return byKey
}

type colPolicy struct {
	n, block, div int
	affine        bool
}

func (p colPolicy) mask(v *columnInfo, x []float32) {
	k := len(v.norm)
	if k%32 != 0 || len(x)%k != 0 || 32%p.block != 0 || 32/p.block%p.div != 0 {
		panic("shape")
	}
	var store [32]unit
	units := store[:32/p.block]
	for len(x) > 0 {
		n := min(p.n, len(x)/k)
		for g := 0; g < k; g += 32 {
			for i := range units {
				u := unit{start: g + i*p.block}
				for j := u.start; j < u.start+p.block; j++ {
					var score float64
					for a := range n {
						z := float64(x[a*k+j])
						if p.affine {
							z -= float64(v.base[j])
						}
						score += z * z
					}
					u.salience += score * v.norm[j]
				}
				units[i] = u
			}
			slices.SortFunc(units, func(a, b unit) int {
				if d := cmp.Compare(a.salience, b.salience); d != 0 {
					return d
				}
				return a.start - b.start
			})
			for _, u := range units[:len(units)/p.div] {
				for a := range n {
					dst := x[a*k+u.start:][:p.block]
					if p.affine {
						copy(dst, v.base[u.start:])
					} else {
						clear(dst)
					}
				}
			}
		}
		x = x[n*k:]
	}
}

func columnStudy(model q.Model) {
	byKey := columnTrain(model)
	names := []string{"base"}
	variants := []colPolicy{{}}
	for _, aff := range []bool{false, true} {
		for _, n := range []int{1, 2} {
			for _, size := range []int{1, 2, 8} {
				for _, div := range []int{2, 4} {
					if div == 4 && (n == 1 || size == 8) {
						continue
					}
					p := colPolicy{n, size, div, aff}
					names = append(names, fmt.Sprintf("mean=%t/n%d/col%d/drop1of%d", aff, n, size, div))
					variants = append(variants, p)
					var mask [3 * 64]float32
					v := columnInfo{norm: make([]float64, 64), base: make([]float32, 64)}
					for i := range mask {
						mask[i] = 1
					}
					for i := range v.base {
						v.base[i] = -1
					}
					p.mask(&v, mask[:])
					for j, value := range mask {
						want := float32(1)
						if j%32 < 32/div {
							want = 0
							if aff {
								want = -1
							}
						}
						if value != want {
							panic("wrong mask")
						}
					}
				}
			}
		}
	}
	total := make([]result, len(names))
	for _, path := range []string{base + "trio-pair.log", base + "trio-prior.log", base + "trio-long.log", old + "trio-cross.log"} {
		local := make([]result, len(names))
		for _, tr := range traces(path) {
			n := len(tr.output) - 1
			ids := slices.Concat(tr.input, tr.output[:n])
			ref := make([]row, n)
			for i, p := range variants {
				calls := 0
				net := reference{m: model}
				net.observe = func(name string, x []float32, k int) {
					if !columnKeys(name) {
						return
					}
					info := byKey[name]
					if info == nil || k != len(info.norm) || len(x) != len(ids)*k {
						panic("shape")
					}
					calls++
					if i > 0 {
						p.mask(info, x[len(tr.input)*k:])
					}
				}
				y := net.forward(ids, n)
				if calls != 2*q.L {
					panic("missing layer")
				}
				for j := range n {
					label := tr.output[j+1]
					r := stats(y[j*q.V:][:ntext], label)
					if i == 0 {
						ref[j] = r
					}
					local[i].add(ref[j], r, label)
					total[i].add(ref[j], r, label)
				}
			}
		}
		fmt.Println(path)
		show(names, local)
	}
	if total[0].n != 1082 {
		panic("size")
	}
	fmt.Println("combined")
	show(names, total)
}
