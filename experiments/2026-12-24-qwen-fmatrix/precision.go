//go:build qwf

package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"runtime"
	"slices"
	"time"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

type precision struct{ Fraction, Percent int }

func (x precision) label() string { return fmt.Sprintf("s%d-p%02d", x.Fraction, x.Percent) }
func settings() []precision {
	var configs []precision
	for n := 7; n >= 2; n-- {
		configs = append(configs, precision{n, 0})
		if n <= 4 {
			for _, pct := range []int{1, 5, 15} {
				configs = append(configs, precision{n, pct})
			}
		}
	}
	return configs
}

type precisionResult struct {
	Mode                         precision
	Changed, Selected, Corrected int
	Trial                        trial
}

func nearestBits(x uint32, n int) uint32 {
	must(n >= 2 && n <= 7, "bad fraction width")
	drop := uint(23 - n)
	mask := uint32(1<<drop) - 1
	v := (x + (mask >> 1) + ((x >> drop) & 1)) &^ mask
	must(v&0x7f800000 != 0x7f800000 && v>>31 == x>>31, "invalid rounded scale")
	return v
}
func checkPlanes(orig, b []byte) {
	must(len(orig) == len(b) && bytes.Equal(orig[:q.Header], b[:q.Header]), "model header changed")
	for _, t := range q.Layout() {
		n := t.Rows * t.Cols / 2
		if t.Cols == 0 {
			n = t.Rows * 4
		}
		must(bytes.Equal(b[t.Off:][:n], orig[t.Off:][:n]), "coefficient or vector changed "+t.Key)
	}
}

// The per-group diagonal error is (s-s')² sum_j(q_j² sum_i(x_ij²)).
// Calibration uses only the original model; normalized column importance
// would give the same order for each matrix. Reuse each order at 1/5/15%.
func scaleOrders(b []byte, imp q.Importance) map[int][]byte {
	out := map[int][]byte{}
	for n := 2; n <= 4; n++ {
		out[n] = make([]byte, 0, q.Weights/q.G)
	}
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			continue
		}
		norm := imp[t.Key]
		must(len(norm) == t.Cols, "missing input moments "+t.Key)
		size := t.Rows * t.Cols / q.G
		energy := make([]float64, size)
		blocks(b, t, func(row, m, k int, raw, sc []byte) {
			a := codes(raw, m, k)
			for i := 0; i < len(a); i += q.G {
				var v float64
				c := i % k
				for j, x := range a[i:][:q.G] {
					v += float64(int(x)*int(x)) * norm[c+j]
				}
				energy[(row*k+i)/q.G] = v
			}
		})
		for n := 2; n <= 4; n++ {
			ranks := make([]uint64, size)
			for j, u := range energy {
				v := q.LE.Uint32(b[t.Scales+4*j:])
				delta := float64(math.Float32frombits(v)) - float64(math.Float32frombits(nearestBits(v, n)))
				val := math.Float32bits(float32(delta * delta * u))
				must(val < 0x7f800000, "invalid multiplier score")
				ranks[j] = uint64(^val)<<32 | uint64(j)
			}
			slices.Sort(ranks)
			flags := make([]byte, size)
			for i := range flags {
				flags[i] = 255
			}
			from := 0
			for _, pct := range []int{1, 5, 15} {
				end := size * pct / 100
				for _, v := range ranks[from:end] {
					flags[uint32(v)] = byte(pct)
				}
				from = end
			}
			out[n] = append(out[n], flags...)
		}
	}
	return out
}
func roundScales(orig []byte, c precision, rank []byte) ([]byte, precisionResult) {
	b := slices.Clone(orig)
	rec := precisionResult{Mode: c}
	record := make([]byte, 0, 2*q.Weights/q.G)
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			continue
		}
		for j := range t.Rows * t.Cols / q.G {
			i := t.Scales + 4*j
			v := q.LE.Uint32(orig[i:])
			y := nearestBits(v, c.Fraction)
			if c.Percent > 0 && rank[len(record)/2] <= byte(c.Percent) {
				rec.Selected++
				z := nearestBits(v, 7)
				if z != y {
					rec.Corrected++
				}
				y = z
			}
			if y != v {
				rec.Changed++
			}
			q.LE.PutUint32(b[i:], y)
			record = q.LE.AppendUint16(record, uint16(y>>16))
		}
	}
	checkPlanes(orig, b)
	must(len(record) == q.Weights/q.G*2, "missing scales")
	write(c.label()+".sc16", record)
	return b, rec
}

func precisionModel(base []byte, item precisionResult) []byte {
	p, err := os.ReadFile(path(item.Mode.label() + ".sc16"))
	check(err)
	b := slices.Clone(base)
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			continue
		}
		for j := range t.Rows * t.Cols / q.G {
			q.LE.PutUint32(b[t.Scales+4*j:], uint32(q.LE.Uint16(p))<<16)
			p = p[2:]
		}
	}
	must(len(p) == 0 && fmt.Sprintf("%x", sha256.Sum256(b)) == item.Trial.ModelSHA, "trial model mismatch")
	checkPlanes(base, b)
	return b
}
func precisionDev() {
	cal, dev := questionLists()
	tok, err := q.OpenTokenizer(*source)
	check(err)
	orig := original()
	m, err := q.Expand(orig)
	check(err)
	imp := q.Importance{}
	start := time.Now()
	examples(tok, m, cal, imp)
	set := examples(tok, m, dev, nil)
	base := evaluate("Q4 multiplier baseline", nil, set)
	save("scale-base.json", base)
	m = nil
	runtime.GC()
	order := scaleOrders(orig, imp)
	fmt.Printf("ranks ready %v\n", time.Since(start))
	var results []precisionResult
	for _, c := range settings() {
		b, rec := roundScales(orig, c, order[c.Fraction])
		v, err := q.Expand(b)
		check(err)
		z := evaluate(c.label(), v, set)
		rec.Trial = makeTrial(c.label(), 0, 0, b, z, base.Total)
		results = append(results, rec)
		fmt.Printf("  corrected %d/%d deltaNLL %+.6f pass %t elapsed %.1fs\n", rec.Corrected, rec.Selected, rec.Trial.DeltaNLL, rec.Trial.Passed, time.Since(start).Seconds())
		save("scale-dev.json", results)
		v = nil
		b = nil
		runtime.GC()
	}
}
