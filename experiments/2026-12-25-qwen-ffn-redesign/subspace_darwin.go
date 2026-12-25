//go:build ffnalternatives && darwin && cgo

package main

/*
#cgo CFLAGS: -DACCELERATE_NEW_LAPACK
#cgo LDFLAGS: -framework Accelerate
#include <Accelerate/Accelerate.h>
// Row-major token x dimension is column-major dimension x token.
// Left singular vectors in this view are the desired input directions.
static int thin(int m,int n,double *a,double *s,double *u, double *work, int lwork) {
    char job='S',no='N';
    int one=1, info=0; double unused;
    dgesvd_(&job,&no,&m,&n,a,&m,s,u,&m,&unused,&one,work,&lwork,&info);
    return info;
}
*/
import "C"
import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"unsafe"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

const highRank = 128

var trainings [q.L][]float64
var bases [q.L][]float64
var ranks = []int{32, 64, 128}
var cuts = []float64{.05, .1, .2, .3, .4, .5, .6, .7, .8}

type plan struct {
	rank                      int
	eps                       float64
	hits, both, used, touched int
}

var survey []*plan
var active *plan
var prefix int
var scanning bool

func trainBasis(l int, a []float32) {
	for _, v := range a {
		trainings[l] = append(trainings[l], float64(v))
	}
}
func thin(a []float64, m, n, k int) []float64 {
	if len(a) != m*n || m < n || k > n || k < 1 {
		panic("SVD shape")
	}
	s := make([]float64, n)
	u := make([]float64, m*n)
	p := func(x []float64) *C.double { return (*C.double)(unsafe.Pointer(&x[0])) }
	work := []float64{0}
	if C.thin(C.int(m), C.int(n), p(a), p(s), p(u), p(work), -1) != 0 {
		panic("SVD query")
	}
	work = make([]float64, int(work[0]))
	if C.thin(C.int(m), C.int(n), p(a), p(s), p(u), p(work), C.int(len(work))) != 0 {
		panic("SVD")
	}
	if !(s[0] >= s[k-1]) || math.IsInf(s[0], 0) {
		panic("singular values")
	}
	u = slices.Clone(u[:m*k])
	for i := range k {
		for j := 0; j <= i; j++ {
			var x float64
			for t := range m {
				x += u[i*m+t] * u[j*m+t]
			}
			if i == j {
				x--
			}
			if !(math.Abs(x) < 1e-9) {
				panic("orthogonality")
			}
		}
	}
	return u
}
func projectRow(x []float32, b []float64, k int, dst []float32, check bool) float64 {
	var norm, inside float64
	for _, v := range x {
		norm += float64(v) * float64(v)
	}
	var dots [highRank]float64
	for i := range k {
		v := b[i*len(x):][:len(x)]
		s := 0.
		for j, z := range x {
			s += float64(z) * v[j]
		}
		inside += s * s
		dots[i] = s
	}
	if !(norm > 0) || !(inside <= norm*1.0000001) {
		panic("projection energy")
	}
	ratio := math.Sqrt(max(0, 1-inside/norm))
	if dst != nil || check {
		direct := 0.
		for i, v := range x {
			w := 0.
			for j := range k {
				w += dots[j] * b[j*len(x)+i]
			}
			direct += (float64(v) - w) * (float64(v) - w)
			if dst != nil {
				dst[i] = float32(w)
			}
		}
		if !(math.Abs(direct/norm-ratio*ratio) < 1e-9) {
			panic("direct residual")
		}
	}
	return ratio
}

func project(l int, a []float32) {
	if !scanning && active == nil {
		return
	}
	values := a[prefix*d:]
	n := len(values) / d
	basis := bases[l]
	for i := 0; i < n; i += 2 {
		size := min(2, n-i)
		var backup [2 * d]float32
		for _, k := range ranks {
			if active != nil && active.rank != k {
				continue
			}
			var residual [2]float64
			for j := range size {
				var dest []float32
				if active != nil {
					dest = backup[j*d:][:d]
				}
				residual[j] = projectRow(values[(i+j)*d:][:d], basis, k, dest, scanning)
			}
			if scanning {
				for _, p := range survey {
					if p.rank == k {
						p.observe(residual, size)
					}
				}
			} else if active.observe(residual, size) {
				copy(values[i*d:(i+size)*d], backup[:size*d])
			}
		}
	}
}
func (p *plan) observe(r [2]float64, n int) bool {
	p.touched += n
	match := true
	for j := range n {
		if r[j] <= p.eps {
			p.hits++
		} else {
			match = false
		}
	}
	if match {
		p.used++
		if n == 2 {
			p.both++
		}
	}
	return match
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
		panic("development")
	}
	_ = calibrate(m, dev)
	for l := range q.L {
		bases[l] = thin(trainings[l], d, 512, highRank)
		trainings[l] = nil
	}
	fmt.Fprintln(os.Stderr, "24 uncentered bases computed")
	for _, k := range ranks {
		for _, eps := range cuts {
			survey = append(survey, &plan{rank: k, eps: eps})
		}
	}
	ref := make([][]pred, len(dev))
	scanning = true
	for i, tr := range dev {
		prefix = len(tr.input)
		ref[i] = run(m, nil, tr, method{name: "dense"}, new(metrics))
		for j, z := range ref[i] {
			if z.id != tr.output[j+1] {
				panic("dense Pi mismatch")
			}
		}
	}
	scanning = false
	fmt.Println("rank\teps\textra_MiB\tdense_hits\tdense_pairs\tdense_groups\tused_groups\ttop1\ttop2_id\tunchanged\tdelta_nll\tread_saving\tfirst_change")
	for _, p := range survey {
		if p.touched != 263*q.L {
			panic("counts")
		}
		active = &plan{rank: p.rank, eps: p.eps}
		var counts metrics
		for i, tr := range dev {
			prefix = len(tr.input)
			got := ref[i]
			if p.used != 0 {
				got = run(m, nil, tr, method{name: "dense"}, &counts)
			}
			first := "-"
			for j, z := range got {
				a := ref[i][j]
				counts.tokens++
				if a.id == z.id {
					counts.same++
				} else if first == "-" {
					first = fmt.Sprint(j + 2)
				}
				if a.next == z.next {
					counts.second++
				}
				counts.nll += z.nll - a.nll
			}
			if first == "-" {
				counts.unchanged++
			}
			counts.change = append(counts.change, first)
		}
		if counts.tokens != 263 || (p.used > 0 && active.touched != 263*q.L) {
			panic("rerun")
		}
		total := (263 - pairs) * q.L
		bytes := int64(active.used)*int64(2*q.F*d*5/8-2*q.F*p.rank*2) - int64(total*2*p.rank*d)
		save := float64(bytes) / float64(total*3*q.F*d*5/8)
		extra := float64(2*q.L*p.rank*(d+2*q.F)) / (1 << 20)
		fmt.Printf("%d\t%.2f\t%.4f\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%+.8f\t%.8f\t%s\n", p.rank, p.eps, extra, p.hits, p.both, p.used, active.used, counts.same, counts.second, counts.unchanged, counts.nll/float64(counts.tokens), save, strings.Join(counts.change, ","))
	}
}
