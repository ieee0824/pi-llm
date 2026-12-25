//go:build ffnalternatives

// The hooks run on the full dense reference. Skipping and re-ranking
// change only the values sent downstream, never its measured runtime.
package main

import (
	"cmp"
	"encoding/gob"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

const validText = 151665
const begin = 4
const end = 20
const warm = 4

type moments struct {
	x, y, xx, xy float64
}
type line struct{ a, b float32 }
type fitted struct {
	slope   [q.L][d]line
	meanCos [q.L]float64
	order   []int
	sim     [][q.L]float64
}
type method struct {
	name                                    string
	layers, block, eighths, proxy, capacity int
	threshold                               float64
	skip                                    [q.L]bool
}
type metrics struct {
	tokens, same, second, samePi, unchanged int
	rows, skipped, projected, both, union   int64
	change                                  []string
	nll, margin                             float64
}

const pairs = 129

var filterResidual func(int, []float32, []float32, []float32)
var filterHidden func(*reference, int, []float32, []float32)

func cosine(x, y []float32) float64 {
	var xx, yy, xy float64
	for i, v := range x {
		a, b := float64(v), float64(v+y[i])
		xx += a * a
		yy += b * b
		xy += a * b
	}
	if xx <= 0 || yy <= 0 {
		panic("empty residual")
	}
	return xy / math.Sqrt(xx*yy)
}

func calibrate(m q.Model, dev []trace) *fitted {
	model := new(fitted)
	var moments [q.L][d]moments
	filterHidden = func(*reference, int, []float32, []float32) {}
	for split := range 4 {
		f, e := os.Open(fmt.Sprintf("build/qwen-10tps/route-%03d.gob", split))
		if e != nil {
			panic(e)
		}
		var examples []struct {
			IDs  []int
			Tail int
		}
		if e = gob.NewDecoder(f).Decode(&examples); e != nil {
			panic(e)
		}
		if e = f.Close(); e != nil {
			panic(e)
		}
		used := 0
		for j, ex := range examples {
			if ex.Tail <= 0 || ex.Tail >= len(ex.IDs) {
				panic("calibration trace")
			}
			if slices.ContainsFunc(dev, func(t trace) bool { return len(ex.IDs) >= len(t.input) && slices.Equal(ex.IDs[:len(t.input)], t.input) }) {
				continue
			}
			size := min(32, ex.Tail)
			start := len(model.sim)
			model.sim = append(model.sim, make([][q.L]float64, size)...)
			seen := 0
			filterResidual = func(l int, x, a, delta []float32) {
				if l != seen || len(x) != len(ex.IDs)*d {
					panic("calibration shape")
				}
				seen++
				for i := range size {
					idx := (len(ex.IDs) - size + i) * d
					c := cosine(x[idx:idx+d], delta[idx:idx+d])
					model.meanCos[l] += c
					model.sim[start+i][l] = c
					for k := range d {
						v, y := float64(a[idx+k]), float64(delta[idx+k])
						z := &moments[l][k]
						z.x += v
						z.xx += v * v
						z.y += y
						z.xy += v * y
					}
				}
			}
			ref := reference{m: m}
			ref.forward(ex.IDs, 1)
			if seen != q.L {
				panic("missing layer")
			}
			fmt.Fprintf(os.Stderr, "shard=%d index=%d positions=%d\n", split, j, size)
			used++
			if used == 4 {
				break
			}
		}
		if used != 4 {
			panic("calibration examples")
		}
	}
	if len(model.sim) != 512 {
		panic("unexpected calibration count")
	}
	n := float64(len(model.sim))
	for l := range q.L {
		model.meanCos[l] /= n
		model.order = append(model.order, l)
		for i, v := range moments[l] {
			x, y := v.x/n, v.y/n
			den := (v.xx/n - x*x) * 1.05
			a := 0.
			if den > 1e-15 {
				a = (v.xy/n - x*y) / den
			}
			model.slope[l][i] = line{float32(a), float32(y - a*x)}
		}
	}
	slices.SortStableFunc(model.order, func(i, j int) int { return cmp.Compare(model.meanCos[j], model.meanCos[i]) })
	return model
}
func (c *fitted) threshold(goal int) float64 {
	lo, hi := -1., 1.
	for range 44 {
		mid := (lo + hi) / 2
		skipped := 0
		for _, v := range c.sim {
			for l := begin; l < end; l++ {
				if v[l] >= mid {
					skipped += end - l - 1
					break
				}
			}
		}
		if skipped > goal*len(c.sim) {
			lo = mid
		} else {
			hi = mid
		}
	}
	return hi
}

type rank struct {
	id  int
	mag float64
}

func strongest(x []float32, block int, work []rank) {
	if len(x) != len(work)*block {
		panic("mask shape")
	}
	for j := range work {
		var score float64
		for _, v := range x[j*block:][:block] {
			score += float64(v) * float64(v)
		}
		work[j] = rank{j, score}
	}
	slices.SortFunc(work, func(a, b rank) int {
		if c := cmp.Compare(b.mag, a.mag); c != 0 {
			return c
		}
		return cmp.Compare(a.id, b.id)
	})
}

// Keep only the largest input coordinates in a cheap proxy and compute
// the original W4 projection for the actual selected outputs. The dense
// oracle defines a ranking, not an achievable speed or accuracy bound.
func (m method) hidden(stats *metrics, r *reference, l int, a, h []float32) {
	n := len(a) / d
	if len(h) != n*q.F {
		panic("intermediate shape")
	}
	score := h
	if m.proxy != 0 {
		small := make([]float32, len(a))
		work := make([]rank, d)
		var prev [d]bool
		for i := range n {
			strongest(a[i*d:][:d], 1, work)
			var mask [d]bool
			for _, v := range work[:d/m.proxy] {
				idx := i*d + v.id
				small[idx] = a[idx]
				mask[v.id] = true
				stats.projected++
			}
			if i%2 != 0 {
				for j, b := range mask {
					if b || prev[j] {
						stats.union++
					}
				}
			}
			prev = mask
		}
		gate := r.linear(q.Layer(l, "mlp.gate_proj.weight"), small, d)
		up := r.linear(q.Layer(l, "mlp.up_proj.weight"), small, d)
		for i, v := range gate {
			gate[i] = v / float32(1+math.Exp(-float64(v))) * up[i]
		}
		score = gate
	}
	count := q.F / m.block
	work := make([]rank, count)
	prev := make([]bool, count)
	for i := range n {
		strongest(score[i*q.F:][:q.F], m.block, work)
		mask := make([]bool, count)
		for _, v := range work[count-count*m.eighths/8:] {
			first := i*q.F + v.id*m.block
			clear(h[first : first+m.block])
			mask[v.id] = true
			stats.skipped += int64(m.block)
			if i%2 == 1 && prev[v.id] {
				stats.both += int64(m.block)
			}
		}
		prev = mask
	}
}

type pred struct {
	id, next int
	nll, gap float64
}

func evaluate(x []float32, label int) pred {
	x = x[:validText]
	a, b := top(x)
	z := 0.
	for _, v := range x {
		z += math.Exp(float64(v - x[a]))
	}
	if !(z >= 1) || math.IsInf(z, 0) {
		panic("nonfinite logits")
	}
	return pred{a, b, math.Log(z) + float64(x[a]-x[label]), float64(x[a] - x[b])}
}

func run(m q.Model, fit *fitted, t trace, mode method, stats *metrics) []pred {
	n := len(t.output) - 1
	ids := slices.Concat(t.input, t.output[:n])
	seen, hidden := 0, 0
	skip := make([]bool, n)
	filterHidden = func(r *reference, l int, a, h []float32) {
		if l != hidden || len(a) != len(ids)*d || len(h) != len(ids)*q.F {
			panic("hidden hook")
		}
		hidden++
		if mode.block != 0 {
			mode.hidden(stats, r, l, a[len(t.input)*d:], h[len(t.input)*q.F:])
		}
	}
	filterResidual = func(l int, x, a, delta []float32) {
		if l != seen || len(x) != len(ids)*d || len(delta) != len(x) {
			panic("residual hook")
		}
		seen++
		stats.rows += int64(n)
		if mode.capacity > 0 {
			single, joint := reuseRows(a, delta, d, len(t.input), mode.capacity, mode.threshold)
			stats.skipped += int64(single * q.F)
			stats.both += int64(joint * q.F)
			return
		}
		prev := false
		for i := range n {
			idx := (len(t.input) + i) * d
			dst := delta[idx : idx+d]
			bypass := mode.skip[l]
			if mode.name == "adaptive" && i >= warm && l >= begin && l < end {
				bypass = skip[i]
				if !bypass && cosine(x[idx:idx+d], dst) >= mode.threshold {
					skip[i] = true
				}
			}
			if bypass {
				if mode.name == "diagonal" {
					for k, v := range fit.slope[l] {
						dst[k] = v.a*a[idx+k] + v.b
					}
				} else {
					clear(dst)
				}
				stats.skipped += q.F
				if i%2 == 1 && prev {
					stats.both += q.F
				}
			}
			prev = bypass
		}
	}
	net := reference{m: m}
	logits := net.forward(ids, n)
	if seen != q.L || hidden != q.L {
		panic("missing hooks")
	}
	out := make([]pred, n)
	for j := range n {
		out[j] = evaluate(logits[j*q.V:][:q.V], t.output[j+1])
	}
	return out
}

func main() {
	b, e := q.CheckFile("build/qwen/boot/model.sfm", "a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf")
	if e != nil {
		panic(e)
	}
	m, e := q.Expand(b)
	if e != nil {
		panic(e)
	}
	path := "experiments/2026-12-25-qwen-15tps/read2-"
	dev := slices.Concat(traces(path+"pair.log"), traces(path+"prior.log"))
	if len(dev) != 5 {
		panic("development set")
	}
	var fit *fitted
	plans := []method{{name: "dense"}}
	if os.Getenv("FFN_REUSE") == "yes" {
		for _, cap := range []int{1, 8, 32} {
			for _, t := range []float64{1, .9999, .999, .99, .95, .9, .8} {
				plans = append(plans, method{name: fmt.Sprintf("reuse-%d", cap), capacity: cap, threshold: t})
			}
		}
	} else {
		fit = calibrate(m, dev)
		for _, k := range []int{1, 2, 4, 6} {
			for _, name := range []string{"static", "diagonal", "adaptive"} {
				p := method{name: name, layers: k}
				if name == "adaptive" {
					p.threshold = fit.threshold(k)
				} else {
					for _, l := range fit.order[:k] {
						p.skip[l] = true
					}
				}
				plans = append(plans, p)
			}
		}
		for _, proxy := range []int{0, 8, 4} {
			for _, block := range []int{1, 32} {
				for j := 1; j <= 4; j++ {
					name := "proxy"
					if proxy == 0 {
						name = "oracle"
					}
					plans = append(plans, method{name: name, eighths: j, proxy: proxy, block: block})
				}
			}
		}
		fmt.Fprintf(os.Stderr, "calibration=%d layer order=%v\n", len(fit.sim), fit.order)
	}
	fmt.Println("rule\tlayers\tthreshold\tselected_zero_based\tproxy_divisor\tblock\tdrop_eighths\tn\tsame_top1\tsame_top2_id\tsame_pi\tunchanged_traces\tmean_delta_nll\tlargest_lost_margin\tskip_one\tskip_both\tnet_one\tnet_pair\tfirst_change_per_trace")
	ref := make([][]pred, len(dev))
	for j, p := range plans {
		var v metrics
		for t, tr := range dev {
			out := run(m, fit, tr, p, &v)
			if j == 0 {
				ref[t] = out
			}
			first := "-"
			for pos, r := range out {
				b := ref[t][pos]
				v.tokens++
				if b.id == r.id {
					v.same++
				} else {
					v.margin = max(v.margin, b.gap)
					if first == "-" {
						first = fmt.Sprint(pos + 2)
					}
				}
				if b.next == r.next {
					v.second++
				}
				if tr.output[pos+1] == r.id {
					v.samePi++
				}
				v.nll += r.nll - b.nll
			}
			if first == "-" {
				v.unchanged++
			}
			v.change = append(v.change, first)
		}
		if v.tokens != 263 || v.rows != 263*q.L {
			panic("position count")
		}
		one := float64(v.skipped) / float64(v.rows*q.F)
		both := float64(v.both) / (pairs * q.L * q.F)
		net := one - 2*float64(v.projected)/float64(3*v.rows*d)
		netPair := both - 2*float64(v.union)/(3*pairs*q.L*d)
		if p.block != 0 && math.Abs(one-float64(p.eighths)/8) > 1e-9 {
			panic("sparse ratio")
		}
		label := "-"
		if p.name == "static" || p.name == "diagonal" {
			label = strings.ReplaceAll(fmt.Sprint(fit.order[:p.layers]), " ", ",")
			if math.Abs(one-float64(p.layers)/q.L) > 1e-9 || math.Abs(one-both) > 1e-9 {
				panic("layer count")
			}
		}
		fmt.Printf("%s\t%d\t%.9f\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%+.8f\t%.6f\t%.6f\t%.6f\t%.6f\t%.6f\t%s\n", p.name, p.layers, p.threshold, label, p.proxy, p.block, p.eighths, v.tokens, v.same, v.second, v.samePi, v.unchanged, v.nll/float64(v.tokens), v.margin, one, both, net, netPair, strings.Join(v.change, ","))
	}
}
