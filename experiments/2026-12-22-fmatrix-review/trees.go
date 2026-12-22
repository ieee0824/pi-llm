package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

type tensor struct {
	Dtype   string
	Shape   []int
	Offsets [2]int `json:"data_offsets"`
}
type treeStats struct {
	Dense, Nonzero, Products, Adds, Depth int
}

func (a *treeStats) merge(b treeStats) {
	a.Dense += b.Dense
	a.Nonzero += b.Nonzero
	a.Products += b.Products
	a.Adds += b.Adds
	a.Depth = max(a.Depth, b.Depth)
}
func (a treeStats) saving() float64 {
	if a.Nonzero == 0 {
		return 0
	}
	return float64(a.Nonzero-a.Products) * 100 / float64(a.Nonzero)
}
func (a treeStats) cells() []string {
	return []string{strconv.Itoa(a.Dense), strconv.Itoa(a.Nonzero), strconv.Itoa(a.Products), strconv.Itoa(a.Adds), strconv.Itoa(a.Depth), fmt.Sprintf("%.6f", a.saving())}
}

// Prim with a zero row as the root. Root edges cost nnz(row). Strict
// improvements only, so an equal-cost non-root parent never replaces zero.
func mst[T comparable](values []T, cols int) (treeStats, []int, []int) {
	n := len(values) / cols
	s := treeStats{Dense: len(values)}
	zero := *new(T)
	parent := make([]int, n)
	depth := make([]int, n)
	cost := make([]int, n)
	for i, x := range values {
		if x != zero {
			cost[i/cols]++
			s.Nonzero++
		}
	}
	for i := range parent {
		parent[i] = -1
	}
	order := make([]int, 0, n)
	for range n {
		j := -1
		for r, d := range cost {
			if d >= 0 && (j < 0 || d < cost[j]) {
				j = r
			}
		}
		s.Products += cost[j]
		if p := parent[j]; p >= 0 {
			s.Adds++
			depth[j] = depth[p] + 1
			s.Depth = max(s.Depth, depth[j])
		}
		cost[j] = -1
		order = append(order, j)
		p := values[j*cols : (j+1)*cols]
		for r, old := range cost {
			if old <= 0 {
				continue
			}
			d := 0
			row := values[r*cols : (r+1)*cols]
			for i, x := range row {
				if x != p[i] {
					d++
				}
			}
			if d < old {
				cost[r] = d
				parent[r] = j
			}
		}
	}
	return s, order, parent
}

// Parent outputs must be unscaled integer sums. Recovering already scaled
// floats would use a different equation. Allow a signed 16-bit difference.
func quantized(w []float32, cols, bits int) []int8 {
	out := make([]int8, len(w))
	limit := float32((int(1) << (bits - 1)) - 1)
	for i := 0; i < len(w); i += cols {
		var peak float32
		for _, x := range w[i : i+cols] {
			peak = max(peak, x, -x)
		}
		if peak == 0 {
			continue
		}
		scale := peak / limit
		for j, x := range w[i : i+cols] {
			z := math.RoundToEven(float64(x / scale))
			check(math.Abs(z) <= float64(limit), "code overflow")
			out[i+j] = int8(z)
		}
	}
	return out
}
func verify(q []int8, k int, s treeStats, order, parent []int) {
	n := len(order)
	done := make([]bool, n)
	total := 0
	for _, r := range order {
		p := parent[r]
		check(!done[r] && (p < 0 || done[p]), "tree dependency")
		done[r] = true
		for j, x := range q[r*k : (r+1)*k] {
			y := int16(0)
			if p >= 0 {
				y = int16(q[p*k+j])
			}
			diff := int16(x) - y
			if diff != 0 {
				total++
			}
			check(y+diff == int16(x), "integer reconstruction")
		}
	}
	check(total == s.Products, "edge totals")
	for trial := range 4 {
		u := make([]int64, k)
		for j := range u {
			switch trial {
			case 0:
				u[j] = 32767
			case 1:
				u[j] = int64(1-2*(j%2)) * 32767
			default:
				u[j] = int64((j*17371+trial*307)%65535 - 32767)
			}
		}
		v := make([]int64, n)
		for _, r := range order {
			p := parent[r]
			var a, b int64
			for j, x := range q[r*k : (r+1)*k] {
				y := int64(0)
				if p >= 0 {
					y = int64(q[p*k+j])
				}
				a += int64(x) * u[j]
				b += (int64(x) - y) * u[j]
			}
			if p >= 0 {
				b += v[p]
			}
			check(a == b, "matvec mismatch")
			v[r] = b
		}
	}
}
func family(name string) string {
	if name == "embed.weight" {
		return "head"
	}
	switch name {
	case "vmix.proj.0.weight", "vmix.proj.1.weight", "kmix.proj.0.weight", "kmix.proj.1.weight":
		return "kv"
	}
	if strings.HasPrefix(name, "layers.") {
		switch strings.Split(name, ".")[2] {
		case "q", "out":
			return "q_out"
		case "up", "gate":
			return "up_gate"
		case "down":
			return "down"
		}
	}
	return ""
}
func trees() {
	b := read(checkpoint + ".safetensors")
	n := int(binary.LittleEndian.Uint64(b))
	var m map[string]tensor
	must(json.Unmarshal(b[8:8+n], &m))
	b = b[8+n:]
	var keys []string
	for k := range m {
		if family(k) != "" {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	check(len(keys) == 30, "weight arrays: ", len(keys))
	header := []string{"format", "matrix", "dense", "nonzero", "products", "parent_adds", "max_parent_edges", "saved_vs_nonzero_pct"}
	save := output("weights.csv", header...)
	sums := output("totals.csv", header...)
	for _, bits := range []int{32, 8, 6, 4} {
		fmtname := fmt.Sprintf("W%d", bits)
		if bits == 32 {
			fmtname = "FP32"
		}
		groups := map[string]*treeStats{}
		for _, name := range keys {
			meta := m[name]
			check(len(meta.Shape) == 2 && meta.Dtype == "F32", "tensor ", name)
			h, k := meta.Shape[0], meta.Shape[1]
			raw := b[meta.Offsets[0]:meta.Offsets[1]]
			check(len(raw) == 4*h*k, "shape ", name)
			w := make([]float32, h*k)
			for i := range w {
				w[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
				check(!math.IsNaN(float64(w[i])) && !math.IsInf(float64(w[i]), 0), "nonfinite")
			}
			var s treeStats
			if bits == 32 {
				s, _, _ = mst(w, k)
			} else {
				q := quantized(w, k, bits)
				s1, order, parent := mst(q, k)
				verify(q, k, s1, order, parent)
				s = s1
			}
			save(append([]string{fmtname, name}, s.cells()...)...)
			for _, group := range []string{"all", family(name)} {
				if groups[group] == nil {
					groups[group] = &treeStats{}
				}
				groups[group].merge(s)
			}
		}
		check(groups["all"].Dense == 989184, "total shape")
		for _, name := range []string{"head", "up_gate", "down", "q_out", "kv", "all"} {
			cells := append([]string{fmtname, name}, groups[name].cells()...)
			sums(cells...)
			if name == "all" {
				fmt.Println(strings.Join(cells, ","))
			}
		}
	}
	save()
	sums()
}
