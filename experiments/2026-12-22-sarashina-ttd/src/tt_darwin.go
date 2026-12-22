//go:build sarafm && darwin && cgo

package main

/*
#cgo CFLAGS: -DACCELERATE_NEW_LAPACK
#cgo LDFLAGS: -framework Accelerate
#include <Accelerate/Accelerate.h>

// Row-major A is column-major A^T. Return the thin factors in row-major
// order, swapping U and V so that A = left * diag(s) * right.
static int tt_svd(int m, int n, double *a, double *left, double *s,
                  double *right, double *work, int lwork, int *iw) {
    char job='S';
    int k = m<n ? m:n, info=0;
    dgesdd_(&job, &n, &m, a, &n, s, right, &n, left, &k, work, &lwork, iw, &info);
    return info;
}
*/
import "C"

import "math"

type ttShape struct{ m, n [4]int }
type ttCore struct {
	m, n, in, out int
	// [incoming rank][output index][input index][outgoing rank].
	data []float64
}
type ttChain [4]ttCore

var ttUp = ttShape{[4]int{4, 4, 10, 28}, [4]int{16, 8, 5, 2}}
var ttDown = ttShape{[4]int{2, 5, 8, 16}, [4]int{28, 10, 4, 4}}

// Index of one mixed-radix row or column in the interleaved tensor.
// The sum of these offsets gives the location of W[row,col].
func (d ttShape) offsets(row bool) []int {
	out := []int{0}
	for k, m := range d.m {
		n := d.n[k]
		size, stride := n, 1
		if row {
			size, stride = m, n
		}
		next := make([]int, 0, len(out)*size)
		for _, base := range out {
			for j := range size {
				next = append(next, base*m*n+j*stride)
			}
		}
		out = next
	}
	return out
}

func (d ttShape) interleave(w []float64) []float64 {
	rows, cols := d.offsets(true), d.offsets(false)
	require(len(w) == len(rows)*len(cols), "TT matrix size")
	a := make([]float64, len(w))
	for i, r := range rows {
		for j, c := range cols {
			a[r+c] = w[i*len(cols)+j]
		}
	}
	return a
}

func ttPtr(a []float64) *C.double { return (*C.double)(&a[0]) }

// Destroys the unfolding. Keep the left singular vectors as the next
// core, and absorb the singular values in the remaining factor.
func ttSplit(a []float64, m, n, rank int) ([]float64, []float64, float64) {
	k := min(m, n)
	require(m*n == len(a) && k >= rank && rank >= 1, "invalid unfolding %dx%d rank %d", m, n, rank)
	left, s, right := make([]float64, m*k), make([]float64, k), make([]float64, k*n)
	iw := make([]C.int, 8*k)
	var q C.double
	info := C.tt_svd(C.int(m), C.int(n), ttPtr(a), ttPtr(left), ttPtr(s), ttPtr(right), &q, -1, &iw[0])
	require(info == 0 && q > 0 && q < 1<<30, "SVD workspace query %d", info)
	work := make([]float64, int(q))
	info = C.tt_svd(C.int(m), C.int(n), ttPtr(a), ttPtr(left), ttPtr(s), ttPtr(right), ttPtr(work), C.int(len(work)), &iw[0])
	require(info == 0, "SVD failed %d", info)
	core := make([]float64, m*rank)
	for i := range m {
		copy(core[i*rank:(i+1)*rank], left[i*k:i*k+rank])
	}
	var loss float64
	for _, z := range s[rank:] {
		loss += z * z
	}
	for i := range rank {
		for j := range n {
			right[i*n+j] *= s[i]
		}
	}
	return core, right[:rank*n], loss
}

func (d ttShape) decompose(w []float64, limit int) (ttChain, float64) {
	a := d.interleave(w)
	var cores ttChain
	var residual float64
	r := 1
	for i := range 4 {
		g := ttCore{m: d.m[i], n: d.n[i], in: r, out: 1}
		width := r * g.m * g.n
		require(len(a)%width == 0, "bad unfolding")
		if i == 3 {
			require(len(a) == width, "last unfolding")
			g.data = a
		} else {
			remaining := len(a) / width
			g.out = min(limit, width, remaining)
			var lost float64
			g.data, a, lost = ttSplit(a, width, remaining, g.out)
			residual += lost
		}
		cores[i], r = g, g.out
	}
	return cores, residual
}

// Reconstruct only for diagnostics. No reconstructed matrices are saved.
func (t ttChain) dense() []float64 {
	a := t[3].data
	var d ttShape
	for i, g := range t {
		d.m[i], d.n[i] = g.m, g.n
	}
	for i := 2; i >= 0; i-- {
		g := t[i]
		m, k, n := g.in*g.m*g.n, g.out, len(a)/g.out
		z := make([]float64, m*n)
		C.cblas_dgemm(C.CblasRowMajor, C.CblasNoTrans, C.CblasNoTrans, C.int(m), C.int(n), C.int(k), 1, ttPtr(g.data), C.int(k), ttPtr(a), C.int(n), 0, ttPtr(z), C.int(n))
		a = z
	}
	rows, cols := d.offsets(true), d.offsets(false)
	w := make([]float64, len(a))
	for i, r := range rows {
		for j, c := range cols {
			w[i*len(cols)+j] = a[r+c]
		}
	}
	return w
}

// Sequentially contract one input mode at a time (eq. 4). No dense W.
func (t ttChain) apply(x []float64) ([]float64, int) {
	prefix, tail, mac := 1, len(x), 0
	for _, g := range t {
		require(tail%g.n == 0 && len(x) == prefix*g.in*tail, "bad TT input")
		tail /= g.n
		y := make([]float64, prefix*g.m*g.out*tail)
		for p := range prefix {
			for a := range g.in {
				for j := range g.m {
					for i := range g.n {
						off := ((p*g.in+a)*g.n + i) * tail
						for b := range g.out {
							dst := ((p*g.m+j)*g.out + b) * tail
							z := g.data[((a*g.m+j)*g.n+i)*g.out+b]
							for k := range tail {
								y[dst+k] += x[off+k] * z
							}
							mac += tail
						}
					}
				}
			}
		}
		prefix *= g.m
		x = y
	}
	require(tail == 1, "TT left dimensions uncontracted")
	return x, mac
}

func ttDifference(ref, other []float64) (float64, float64) {
	require(len(other) == len(ref), "lengths differ")
	var energy, diff float64
	for i, x := range ref {
		energy += x * x
		v := other[i] - x
		diff += v * v
	}
	require(energy > 0 && !math.IsNaN(diff) && !math.IsInf(diff, 0), "non-finite result")
	return energy, diff
}
