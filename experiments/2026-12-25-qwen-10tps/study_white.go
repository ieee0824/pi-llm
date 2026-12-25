//go:build qwenstudy

package main

import (
	"encoding/binary"
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"math"
	"math/rand/v2"
	"os"
	"slices"
)

func whitenChol(x []float32, n int, damp float64) []float32 {
	if len(x) != n*n {
		panic("input size")
	}
	var trace float64
	for i := range n {
		trace += float64(x[i*n+i])
	}
	a := make([]float32, len(x))
	for i := range n {
		for j := 0; j <= i; j++ {
			sum := float64(x[i*n+j])
			for k := 0; k < j; k++ {
				sum -= float64(a[i*n+k]) * float64(a[j*n+k])
			}
			if i == j {
				sum += trace * damp / float64(n)
				if !(sum > 0) {
					panic("nonpositive cholesky pivot")
				}
				a[i*n+j] = float32(math.Sqrt(sum))
			} else {
				a[i*n+j] = float32(sum / float64(a[j*n+j]))
			}
		}
	}
	return a
}
func rightSpace(cov []float32, steps int) []float32 {
	const k = laneWidth + 32
	gen := rand.New(rand.NewPCG(100, 10))
	a := make([]float32, k*d)
	for i := range a {
		a[i] = gen.Float32() - .5
	}
	b := make([]float32, len(a))
	for epoch := range steps {
		if epoch > 0 {
			product(a, cov, b, k, d, d)
			a, b = b, a
		}
		// Twopass modified Gram-Schmidt handles nearly collinear products.
		for i := range k {
			row := a[i*d:][:d]
			for range 2 {
				for j := range i {
					prev := a[j*d:][:d]
					var sum float64
					for z, v := range row {
						sum += float64(v) * float64(prev[z])
					}
					for z, v := range prev {
						row[z] -= float32(sum) * v
					}
				}
			}
			var norm float64
			for _, v := range row {
				norm += float64(v) * float64(v)
			}
			if !(norm > 0) {
				panic("singular subspace")
			}
			scale := float32(1 / math.Sqrt(norm))
			for z := range row {
				row[z] *= scale
			}
		}
	}
	return a[:laneWidth*d]
}
func colCov(x []float32) []float32 {
	n := len(x) / d
	xt := make([]float32, len(x))
	transData(x, xt, n, d)
	xx := make([]float32, d*d)
	product(xt, xt, xx, d, d, n)
	return xx
}
func transposeN(x []float32, n int) []float32 {
	b := make([]float32, len(x))
	transData(x, b, len(x)/n, n)
	return b
}
func whitePair(x, emb []float32, ids []int) ([]float32, []float32) {
	xx := colCov(x)
	L := whitenChol(xx, d, 1e-5)
	w := slices.Clone(emb[:laneRows*d])
	for _, id := range ids[:6144] {
		if id < laneRows {
			clear(w[id*d:][:d])
		}
	}
	ww := colCov(w)
	b := make([]float32, d*d)
	a := make([]float32, d*d)
	lt := transposeN(L, d)
	product(lt, ww, b, d, d, d)
	product(b, lt, a, d, d, d)
	// H contains the dominant right singular vectors of W*L.
	// Each hidden x uses H L^-1, each column w uses H L^T.
	H := rightSpace(a, 10)
	wb := make([]float32, len(H))
	product(H, L, wb, laneWidth, d, d)
	xb := slices.Clone(H)
	for i := range laneWidth {
		row := xb[i*d:][:d]
		for j := d - 1; j >= 0; j-- {
			row[j] /= L[j*d+j]
			for k, w := range L[j*d:][:j] {
				row[k] -= row[j] * w
			}
		}
	}
	tmp := make([]float32, len(H))
	product(xb, lt, tmp, laneWidth, d, d)
	var err float32
	for i := range tmp {
		err = max(err, float32(math.Abs(float64(tmp[i]-H[i]))))
	}
	if err > 1e-3 {
		panic("triangular solve")
	}
	fmt.Printf("cholesky observations=%d residual=%g\n", len(x)/d, err)
	return wb, xb
}
func twist(p []float32) {
	gen := rand.New(rand.NewPCG(999, 77))
	for i := range laneWidth {
		s := float32(1 / math.Sqrt(laneWidth))
		if gen.Uint64()&1 == 0 {
			s = -s
		}
		for j := range d {
			p[i*d+j] *= s
		}
	}
	for k := 1; k < laneWidth; k *= 2 {
		for j := 0; j < laneWidth; j += k * 2 {
			for i := 0; i < k*d; i++ {
				a, b := j*d+i, (j+k)*d+i
				p[a], p[b] = p[a]+p[b], p[a]-p[b]
			}
		}
	}
}
func balance(wb, xb, emb []float32) {
	tmp := make([]float32, laneRows*laneWidth)
	product(emb[:laneRows*d], wb, tmp, laneRows, laneWidth, d)
	var sd [laneWidth]float64
	var total float64
	for i, v := range tmp {
		sd[i%laneWidth] += float64(v) * float64(v)
		total += float64(v) * float64(v)
	}
	for i, v := range sd {
		scale := float32(math.Sqrt((total / laneWidth) / v))
		for j := range d {
			wb[i*d+j] *= scale
			xb[i*d+j] /= scale
		}
	}
}
func exportFloats(name string, data []float32) {
	b := make([]byte, 0, 4*len(data))
	for _, v := range data {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			panic("non-finite")
		}
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(v))
	}
	check(os.WriteFile(work+"/"+name+".bin", b, 0644))
}
func assessWhite(name string, wb, xb, emb []float32, ids []int, probe []rescueCase) {
	tab := laneTable{xb, make([]float32, laneRows*laneWidth), make([]bool, pieces)}
	product(emb[:laneRows*d], wb, tab.table, laneRows, laneWidth, d)
	approxQ4(tab.table)
	for _, id := range ids[:6144] {
		tab.fixed[id] = true
		if id < laneRows {
			clear(tab.table[id*laneWidth:][:laneWidth])
		}
	}
	var h []float32
	for _, v := range probe {
		h = append(h, v.Vector...)
	}
	out := make([]float32, len(probe)*laneWidth)
	product(h, xb, out, len(probe), laneWidth, d)
	var miss, alt [7]int
	var top1, runner int
	for i, r := range probe {
		v := out[i*laneWidth:][:laneWidth]
		if r.ID >= 0 && (r.Passed || tab.rank(r.ID, v) > 2) {
			miss[r.Group]++
			top1++
		}
		if r.Alt >= 0 && !r.Passed && tab.rank(r.Alt, v) > 2 {
			alt[r.Group]++
			runner++
		}
	}
	fmt.Printf("mode=%s top=%d %v runner_when_searched=%d %v\n", name, top1, miss, runner, alt)
	exportFloats(name+"-w", wb)
	exportFloats(name+"-x", xb)
}
func whiteStudy() {
	var old []float32
	var probe []rescueCase
	load("basis-fit", &old)
	load("probe-miss", &probe)
	old = old[:laneWidth*d]
	ids := frozenGate()
	emb := model()[q.Emb]
	var x []float32
	for _, s := range rescueFit() {
		x = append(x, s.Hidden...)
	}
	w, b := whitePair(x, emb, ids)
	for i, pair := range [][2][]float32{{old, old}, {w, b}} {
		for k := range 4 {
			wb, xb := slices.Clone(pair[0]), slices.Clone(pair[1])
			if k&1 != 0 {
				balance(wb, xb, emb)
			}
			if k&2 != 0 {
				twist(wb)
				twist(xb)
			}
			assessWhite(fmt.Sprintf("white%d%d", i, k), wb, xb, emb, ids, probe)
		}
	}
}
