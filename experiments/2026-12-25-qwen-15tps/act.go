//go:build qwact

// Activation sensitivity, independent of the USB code and the QPU simulator.
package main

import (
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"hash/crc32"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
)

const ntext = 151665
const base = "experiments/2026-12-25-qwen-15tps/"
const old = "experiments/2026-12-25-qwen-10tps/"

func packed() {
	rng := rand.New(rand.NewPCG(617, 731))
	const total = 100000
	for i := range total {
		var sum, bias, partial, weights uint32
		var da, db int
		for j := range 32 {
			a, b, w := rng.IntN(255)-127, rng.IntN(255)-127, rng.IntN(16)-8
			if i < 8 {
				a, b, w = -127, -127, -8
				if i&1 != 0 {
					a = 127
				}
				if i&2 != 0 {
					b = 127
				}
				if i&4 != 0 {
					w = 7
				}
			}
			if i >= 8 && i < 16 {
				w = 0
			}
			p := uint32(a + (b+128)*65536)
			if p > 0xffffff {
				panic("mul24 overflow")
			}
			sum += uint32(w+8) * p
			bias += 8 * p
			weights += uint32(w + 8)
			partial += uint32(w+8) << uint(8*(j%4))
			da += a * w
			db += b * w
		}
		// Four independent byte sums, never exceeding 8*15=120.
		pair := (partial & 0x00ff00ff) + ((partial >> 8) & 0x00ff00ff)
		right := (pair + (pair >> 16)) & 511
		if right != weights {
			panic("weight sum")
		}
		r := (sum - bias + 0x80008000 - (right << 23)) ^ 0x8000
		if int(int16(r)) != da || int(int16(r>>16)) != db {
			panic("borrow or carry")
		}
	}
	fmt.Printf("integer_groups=%d exact, group=32, range=-32512..32512\n", total)
}

type row struct {
	first, second   int
	peak, prob, nll float64
	margin          float32
}

func stats(x []float32, label int) row {
	a, b := top(x)
	total := 0.
	for _, v := range x {
		total += math.Exp(float64(v - x[a]))
	}
	return row{a, b, float64(x[a]), 1 / total, math.Log(total) + float64(x[a]-x[label]), x[a] - x[b]}
}

type result struct {
	n, first, second, label int
	pd, delta, gap, peak    float64
}

func (r *result) add(x, y row, target int) {
	r.n++
	if x.first == y.first {
		r.first++
	} else {
		r.gap += float64(x.margin)
		r.peak = max(r.peak, float64(x.margin))
	}
	if x.second == y.second {
		r.second++
	}
	if y.first == target {
		r.label++
	}
	r.pd += math.Abs(x.prob - y.prob)
	r.delta += y.nll - x.nll
}
func quant(v []float32, group int) {
	for len(v) > 0 {
		x := v[:group]
		v = v[group:]
		a := float32(0)
		for _, z := range x {
			a = max(a, z, -z)
		}
		if a == 0 {
			continue
		}
		inv := 127 / a
		for j, z := range x {
			x[j] = float32(math.RoundToEven(float64(z*inv))) * (a / 127)
		}
	}
}
func assess(model q.Model, t trace, mode string) []row {
	r := reference{m: model}
	r.observe = func(name string, x []float32, k int) {
		if mode == "base" {
			return
		}
		style, role, joined := strings.Cut(mode, "/")
		if !joined {
			role = mode
		}
		gu := strings.HasSuffix(name, "mlp.gate_proj.weight")
		dn := strings.HasSuffix(name, "mlp.down_proj.weight")
		if !(gu || dn) || (role == "up" && dn) || (role == "down" && gu) {
			return
		}
		if style == "three" {
			for a := len(t.input) * k; a < len(x); a += 32 {
				z, step := qSigned("l1", x[a:a+32], false, 0)
				for i, v := range z {
					x[a+i] = float32(v) * step
				}
			}
			return
		}
		if joined {
			bounded(style, name, x[len(t.input)*k:])
			return
		}
		g := 32
		if mode == "row" {
			g = k
		}
		// Gate and up consume the same vector; mutate it just once.
		quant(x[len(t.input)*k:], g)
	}
	res := make([]row, len(t.output)-1)
	ids := slices.Concat(t.input, t.output[:len(res)])
	y := r.forward(ids, len(res))
	for i := range res {
		res[i] = stats(y[i*q.V:][:ntext], t.output[i+1])
	}
	return res
}
func main() {
	if len(os.Args) > 2 || (len(os.Args) == 2 && !slices.Contains([]string{"--gate-data", "--three", "--columns", "--sparse", "--factors", "--bounds"}, os.Args[1])) {
		fmt.Fprintln(os.Stderr, "usage: act [--gate-data|--three|--columns|--sparse|--factors|--bounds]")
		os.Exit(2)
	}
	packed()
	b, e := os.ReadFile("build/qwen/boot/model.sfm")
	if e != nil || crc32.ChecksumIEEE(b) != 0xbe34a60c {
		panic("QW41")
	}
	m, e := q.Expand(b)
	if e != nil {
		panic(e)
	}
	if len(os.Args) > 1 && os.Args[1] == "--gate-data" {
		exportGate(m)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--columns" {
		columnStudy(m)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--sparse" {
		sparsity(m)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--factors" {
		factors(b, m)
		return
	}
	names := []string{"base", "all", "up", "down", "row"}
	if len(os.Args) > 1 && os.Args[1] == "--three" {
		check3()
		names = []string{"base", "three/all", "three/up", "three/down"}
	}
	if len(os.Args) > 1 && os.Args[1] == "--bounds" {
		signedTest()
		limits(b)
		names = []string{"base"}
		for _, policy := range []string{"plain", "global", "column", "low", "bounded", "l1"} {
			for _, role := range []string{"all", "up", "down"} {
				names = append(names, policy+"/"+role)
			}
		}
	}
	total := make([]result, len(names))
	for _, file := range []string{base + "trio-pair.log", base + "trio-prior.log", base + "trio-long.log", old + "trio-cross.log"} {
		local := make([]result, len(names))
		for _, t := range traces(file) {
			var ref []row
			for i, name := range names {
				rows := assess(m, t, name)
				if i == 0 {
					ref = rows
				}
				for j, r := range rows {
					local[i].add(ref[j], r, t.output[j+1])
					total[i].add(ref[j], r, t.output[j+1])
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
func show(names []string, rows []result) {
	for j, r := range rows {
		fmt.Printf("%5s n=%d agree=%d second=%d pi_label=%d mean_abs_peakprob_delta=%.7f delta_nll=%+.7f changed_mean_gap=%.5f max_gap=%.5f\n", names[j], r.n, r.first, r.second, r.label, r.pd/float64(r.n), r.delta/float64(r.n), r.gap/float64(max(1, r.n-r.first)), r.peak)
	}
}
