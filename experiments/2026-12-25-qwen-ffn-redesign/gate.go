//go:build ffngate

// A dense teacher-forced sensitivity test, never a speed measurement.
// The production reference is called with a hook before computing Up.
package main

import (
	"cmp"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

const mainRows = 4608
const validText = 151665

type mask [mainRows / 32]uint32
type selection struct {
	block, skip int
	weight      bool
}
type scores struct {
	value float64
	start int
}
type totals struct {
	tokens, first, second, label, equalTraces int
	changes                                   []string
	nll, maxMargin                            float64
	units, pairs, u, d, u2, d2                int
}

var meta [q.L][]float64
var shift *centers

func initWeights(m q.Model) {
	for l := range q.L {
		up := m[q.Layer(l, "mlp.up_proj.weight")]
		down := m[q.Layer(l, "mlp.down_proj.weight")]
		dd := make([]float64, q.F)
		for i, v := range down {
			dd[i%q.F] += float64(v) * float64(v)
		}
		for i := range q.F {
			var s float64
			for _, v := range up[i*q.D:][:q.D] {
				s += float64(v) * float64(v)
			}
			dd[i] *= s
		}
		meta[l] = dd
	}
}
func (s selection) choose(v []float32, l int, work []scores) (out mask) {
	if s.block == 0 {
		return
	}
	if len(v) != q.F || len(work)*s.block != mainRows {
		panic("wrong width")
	}
	for i := range work {
		row := scores{start: i * s.block}
		for j := row.start; j < row.start+s.block; j++ {
			x := float64(v[j])
			y := x / (1 + math.Exp(-x))
			if shift != nil {
				y -= float64(shift[l][j].value)
			}
			e := y * y
			if s.weight {
				e *= meta[l][j]
			}
			row.value += e
		}
		work[i] = row
	}
	slices.SortFunc(work, func(a, b scores) int {
		if d := cmp.Compare(a.value, b.value); d != 0 {
			return d
		}
		return a.start - b.start
	})
	for _, entry := range work[:len(work)*s.skip/8] {
		for j := entry.start; j < entry.start+s.block; j++ {
			out[j/32] |= uint32(1) << uint(j%32)
			if shift == nil {
				v[j] = 0
			} else {
				v[j] = shift[l][j].raw
			}
		}
	}
	return out
}
func (out *totals) record(m mask, prev *mask) {
	out.units++
	if prev != nil {
		out.pairs++
	}
	for i, b := range m {
		if b == 0xffffffff {
			out.d += 32
		}
		if b&65535 == 65535 {
			out.u += 16
		}
		if b>>16 == 65535 {
			out.u += 16
		}
		if prev != nil {
			b &= prev[i]
			if b == 0xffffffff {
				out.d2 += 32
			}
			if b&65535 == 65535 {
				out.u2 += 16
			}
			if b>>16 == 65535 {
				out.u2 += 16
			}
		}
	}
}

type pred struct {
	t, runner int
	gap, nll  float64
}

func eval(x []float32, label int) pred {
	x = x[:validText]
	a, b := top(x)
	z := 0.
	for _, v := range x {
		z += math.Exp(float64(v - x[a]))
	}
	return pred{a, b, float64(x[a] - x[b]), math.Log(z) + float64(x[a]-x[label])}
}

var chooseFF func(int, []float32)

func test(m q.Model, tr trace, s selection, r *totals) []pred {
	n := len(tr.output) - 1
	ids := slices.Concat(tr.input, tr.output[:n])
	net := reference{m: m}
	work := make([]scores, mainRows/max(s.block, 1))
	layer := 0
	chooseFF = func(l int, x []float32) {
		if l != layer || len(x) != len(ids)*q.F {
			panic("gate mismatch")
		}
		layer++
		var previous mask
		for i := 0; i < n; i++ {
			gate := x[(len(tr.input)+i)*q.F:][:q.F]
			v := s.choose(gate, l, work)
			if i%2 == 0 {
				r.record(v, nil)
			} else {
				r.record(v, &previous)
			}
			previous = v
		}
	}
	logits := net.forward(ids, n)
	if layer != q.L {
		panic("layer count")
	}
	y := make([]pred, n)
	for i := range y {
		y[i] = eval(logits[i*q.V:][:q.V], tr.output[i+1])
	}
	return y
}
func checks() {
	for _, b := range []int{1, 16, 32} {
		for skip := 1; skip <= 5; skip++ {
			s := selection{block: b, skip: skip}
			work := make([]scores, mainRows/b)
			v := make([]float32, q.F)
			for i := range v {
				v[i] = 1
			}
			m := s.choose(v, 0, work)
			var r totals
			r.record(m, &m)
			want := mainRows * skip / 8
			if r.u != want || r.d != want || r.u2 != want || r.d2 != want {
				panic("mask size")
			}
			for i, x := range v {
				if (i < want) != (x == 0) {
					panic("bad tie or tail")
				}
			}
			var inv mask
			for i, w := range m {
				inv[i] = ^w
			}
			r = totals{}
			r.record(m, &inv)
			if r.u2+r.d2 != 0 {
				panic("paired interval")
			}
		}
	}
}
func main() {
	checks()
	b, err := q.CheckFile("build/qwen/boot/model.sfm", "a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf")
	if err != nil {
		panic(err)
	}
	m, err := q.Expand(b)
	if err != nil {
		panic(err)
	}
	initWeights(m)
	path := "experiments/2026-12-25-qwen-15tps/read2-"
	all := slices.Concat(traces(path+"pair.log"), traces(path+"prior.log"))
	if len(all) != 5 {
		panic("expected 5 development questions")
	}
	if len(os.Args) == 2 && os.Args[1] == "--shift" {
		shift = calibrate(m, all)
	} else if len(os.Args) > 1 {
		panic("usage: gate.sh [--shift]")
	}
	plans := []selection{{}}
	for _, b := range []int{32, 16, 1} {
		for _, weighted := range []bool{false, true} {
			for skip := 1; skip <= 5; skip++ {
				plans = append(plans, selection{b, skip, weighted})
			}
		}
	}
	ref := make([][]pred, len(all))
	fmt.Println("rule\tblock\tdrop_eighths\tn\tsame_top1\tsame_top2_id\tsame_pi\tunchanged_traces\tmean_delta_nll\tlargest_lost_margin\tup16_single\tdown32_single\tup16_pair\tdown32_pair\tfirst_change_per_trace")
	for j, s := range plans {
		var r totals
		for t, tr := range all {
			y := test(m, tr, s, &r)
			if j == 0 {
				ref[t] = y
			}
			change := "-"
			for i, b := range y {
				a := ref[t][i]
				r.tokens++
				if a.t == b.t {
					r.first++
				} else {
					r.maxMargin = max(r.maxMargin, a.gap)
					if change == "-" {
						change = fmt.Sprint(i + 2)
					}
				}
				if a.runner == b.runner {
					r.second++
				}
				if b.t == tr.output[i+1] {
					r.label++
				}
				r.nll += b.nll - a.nll
			}
			if change == "-" {
				r.equalTraces++
			}
			r.changes = append(r.changes, change)
		}
		if r.tokens != 263 || r.units != r.tokens*q.L || r.pairs != 129*q.L {
			panic("missing positions")
		}
		name := "gate"
		if s.weight {
			name = "gate_norm"
		}
		if j == 0 {
			name = "dense"
		} else if shift != nil {
			name = "shift_" + name
		}
		one, two := float64(mainRows*r.units), float64(mainRows*r.pairs)
		fmt.Printf("%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%+.8f\t%.6f\t%.6f\t%.6f\t%.6f\t%.6f\t%s\n",
			name, s.block, s.skip, r.tokens, r.first, r.second, r.label, r.equalTraces, r.nll/float64(r.tokens), r.maxMargin, float64(r.u)/one, float64(r.d)/one, float64(r.u2)/two, float64(r.d2)/two, strings.Join(r.changes, ","))
		if os.Getenv("FFN_CHECK") == "yes" && j == 1 {
			return
		}
	}
}
