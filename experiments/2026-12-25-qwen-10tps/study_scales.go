//go:build qwenstudy

package main

import (
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"math"
)

// A scale can be put back without storing the full original twice.
// Round a normal f32 to FP16 and retain the discarded bits for RAM handoff.
func census() {
	b := read("build/qwen/boot/model.sfm")
	var n, zero, out int
	lo, hi := float32(100), float32(0)
	var maxRel, sq float64
	for _, t := range q.Layout() {
		for i := range t.Rows * t.Cols / 32 {
			bits := q.LE.Uint32(b[t.Scales+i*4:])
			v := float32(math.Abs(float64(math.Float32frombits(bits))))
			n++
			if v == 0 {
				zero++
				continue
			}
			lo = min(lo, v)
			hi = max(hi, v)
			rounded := (bits + 0x1000) & ^uint32(0x1fff)
			if exp := (rounded >> 23) & 255; exp < 113 || exp > 142 {
				out++
			}
			v2 := math.Float32frombits(rounded)
			rel := math.Abs(float64(v2-math.Float32frombits(bits)) / float64(v))
			maxRel = max(maxRel, rel)
			sq += rel * rel
		}
	}
	fmt.Printf("coeff=%d scales=%d zeros=%d out_of_half_range=%d min_nonzero=%g max=%g rounded_rel_error max=%.8g rms=%.8g\n", n*32, n, zero, out, lo, hi, maxRel, math.Sqrt(sq/float64(n-zero)))
}

// The device rounds the magnitude upward on exact ties. A full-model
// teacher-forced comparison isolates this rounding from changes in history.
func verifyHalf() {
	var set []sample
	load("dev", &set)
	raw := read("build/qwen/boot/model.sfm")
	for _, t := range q.Layout() {
		for i := range t.Rows * t.Cols / q.G {
			p := raw[t.Scales+i*4:]
			h := (q.LE.Uint32(p) + 0x1000) &^ uint32(0x1fff)
			if e := h >> 23 & 255; e < 113 || e > 142 {
				panic("scale not normal")
			}
			q.LE.PutUint32(p, h)
		}
	}
	m, err := q.Expand(raw)
	check(err)
	var total [2][5]int
	for i, s := range set {
		r := reference{m: m}
		y := r.forward(s.IDs[:len(s.IDs)-1], s.Tail)
		var counts [5]int
		for j := range s.Tail {
			a, b := top(y[j*q.V:][:pieces])
			truth := s.IDs[len(s.IDs)-s.Tail+j]
			if a == s.Top[j] {
				counts[1]++
				if b == s.Runner[j] {
					counts[2]++
				}
			} else {
				fmt.Printf("change sequence=%d position=%d old=%d new=%d\n", i+1, j+1, s.Top[j], a)
			}
			if s.Top[j] == truth {
				counts[3]++
			}
			if a == truth {
				counts[4]++
			}
			counts[0]++
		}
		k := 0
		if i >= 6 {
			k = 1
		}
		for j, v := range counts {
			total[k][j] += v
		}
		fmt.Printf("seq=%d kind=%s n=%d winner=%d top2=%d label_old=%d label_half=%d\n", i+1, s.Kind, s.Tail, counts[1], counts[2], counts[3], counts[4])
	}
	for i, v := range total {
		fmt.Printf("set=%d n=%d winner=%d top2=%d label_old=%d label_half=%d\n", i, v[0], v[1], v[2], v[3], v[4])
	}
}
