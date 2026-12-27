//go:build ffnzero

package main

import (
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"math"
	"math/bits"
	"slices"
	"strings"
)

const groups = q.F / 32
const rows = q.D / 16

type vector [groups]uint32
type matrix [rows]vector

func mask(x []float32) (out uint32) {
	if len(x) != 32 {
		panic("width")
	}
	for i, v := range x {
		if math.Float32bits(v)&0x7fffffff >= 0x7f800000 {
			panic("nonfinite")
		}
		if v != 0 {
			out |= 1 << i
		}
	}
	return
}

type counts struct{ units, zero, skip1, skip8, skip32 int }

func (c *counts) add(w *matrix, x vector) {
	c.units++
	for j, m := range x {
		c.zero += 32 - bits.OnesCount32(m)
		for r := range w {
			p := w[r][j] & m
			c.skip1 += 32 - bits.OnesCount32(p)
			for k := 0; k < 32; k += 8 {
				if byte(p>>k) == 0 {
					c.skip8++
				}
			}
			if p == 0 {
				c.skip32++
			}
		}
	}
}
func (c counts) show(tag string) {
	cells := c.units * q.F
	fmt.Printf("%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\n", tag, c.units, c.zero, cells, c.skip1, cells*rows, c.skip8, cells*rows/8, c.skip32, cells*rows/32)
}
func check() {
	var w matrix
	var x [32]float32
	x[0] = math.Float32frombits(1 << 31)
	x[31] = -1
	x[8] = 1
	if mask(x[:]) != 0x80000100 {
		panic("mask")
	}
	w[0][0] = 0xff
	var c counts
	c.add(&w, vector{mask(x[:])})
	if c.skip32 != rows*groups || c.zero != q.F-2 {
		panic("disjoint")
	}
	w[0][0] |= 1<<31 | 1<<8
	c = counts{}
	c.add(&w, vector{mask(x[:])})
	if c.skip32 != rows*groups-1 || c.skip1 != q.F*rows-2 || c.skip8 != q.F*rows/8-2 {
		panic("overlap")
	}
}
func main() {
	check()
	b, e := q.CheckFile("build/qwen/boot/model.sfm", "a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf")
	if e != nil {
		panic(e)
	}
	m, e := q.Expand(b)
	if e != nil {
		panic(e)
	}
	path := "experiments/2026-12-25-qwen-15tps/read2-"
	all := slices.Concat(traces(path+"pair.log"), traces(path+"prior.log"))
	if len(all) != 5 {
		panic("questions")
	}
	var weights [q.L]matrix
	var wc counts
	for l := range q.L {
		w := m[q.Layer(l, "mlp.down_proj.weight")]
		if len(w) != q.D*q.F {
			panic("down weights")
		}
		for i := range q.D {
			for j := range groups {
				u := mask(w[i*q.F+32*j:][:32])
				weights[l][i/16][j] |= u
				wc.zero += 32 - bits.OnesCount32(u)
			}
		}
		var ones vector
		for i := range ones {
			ones[i] = ^uint32(0)
		}
		wc.add(&weights[l], ones)
	}
	fmt.Println("condition\tlayer_units\tzero\telements\tskip16x1\tn16x1\tskip16x8\tn16x8\tskip16x32\tn16x32")
	fmt.Printf("weights\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\n", q.L, wc.zero, q.D*q.F*q.L, wc.skip1, q.L*q.F*rows, wc.skip8, q.L*q.F*rows/8, wc.skip32, q.L*q.F*rows/32)
	seen := map[string]bool{}
	var total [2]counts
	for t, tr := range all {
		k := fmt.Sprint(tr.input)
		if seen[k] {
			panic("duplicate prompt")
		}
		seen[k] = true
		n := len(tr.output) - 1
		ids := slices.Concat(tr.input, tr.output[:n])
		var c [2]counts
		l := 0
		net := reference{m: m, observe: func(key string, x []float32, width int) {
			if !strings.HasSuffix(key, "mlp.down_proj.weight") {
				return
			}
			if key != q.Layer(l, "mlp.down_proj.weight") || width != q.F || len(x) != len(ids)*q.F {
				panic("hook")
			}
			var prev vector
			for i := range n {
				var a vector
				for j := range groups {
					a[j] = mask(x[(len(tr.input)+i)*q.F+j*32:][:32])
				}
				c[0].add(&weights[l], a)
				if i%2 == 1 {
					for j := range a {
						a[j] |= prev[j]
					}
					c[1].add(&weights[l], a)
				} else {
					prev = a
				}
			}
			l++
		}}
		net.forward(ids, n)
		if l != q.L {
			panic("layers")
		}
		for i, v := range c {
			v.show(fmt.Sprintf("q%d-width%d", t+1, i+1))
			total[i].units += v.units
			total[i].zero += v.zero
			total[i].skip1 += v.skip1
			total[i].skip8 += v.skip8
			total[i].skip32 += v.skip32
		}
	}
	if total[0].units != 263*q.L || total[1].units != 129*q.L {
		panic("count")
	}
	total[0].show("all-width1")
	total[1].show("all-width2")
}
