//go:build sarafm

package main

/*
#cgo CFLAGS: -DACCELERATE_NEW_LAPACK
#cgo LDFLAGS: -framework Accelerate
#include <Accelerate/Accelerate.h>
*/
import "C"
import (
	"math"
	"unsafe"
)

func ptr(x []float32) *C.float { return (*C.float)(unsafe.Pointer(&x[0])) }

// The same causal mask, RoPE, and GQA as the short-context reference,
// with the dense products handled by the system FP32 BLAS.
func (a architecture) fast(begin []int, q, k, v []float32) []float32 {
	out := make([]float32, len(q))
	kv := a.KV * a.Head
	for e, off := range begin[:len(begin)-1] {
		end := begin[e+1]
		n := end - off
		a.rotate(q[off*a.D:end*a.D], a.H, n)
		a.rotate(k[off*kv:end*kv], a.KV, n)
		score := make([]float32, n*n)
		for h := range a.H {
			qo := off*a.D + h*a.Head
			ko := off*kv + (h/(a.H/a.KV))*a.Head
			C.cblas_sgemm(C.CblasRowMajor, C.CblasNoTrans, C.CblasTrans, C.int(n), C.int(n), C.int(a.Head), C.float(1/math.Sqrt(float64(a.Head))), ptr(q[qo:]), C.int(a.D), ptr(k[ko:]), C.int(kv), 0, ptr(score), C.int(n))
			for i := range n {
				part := score[i*n : i*n+i+1]
				mx := part[0]
				for _, x := range part {
					mx = max(mx, x)
				}
				den := 0.0
				for j, x := range part {
					u := math.Exp(float64(x - mx))
					den += u
					part[j] = float32(u)
				}
				for j := range part {
					part[j] /= float32(den)
				}
				clear(score[i*n+i+1 : (i+1)*n])
			}
			C.cblas_sgemm(C.CblasRowMajor, C.CblasNoTrans, C.CblasNoTrans, C.int(n), C.int(a.Head), C.int(n), 1, ptr(score), C.int(n), ptr(v[ko:]), C.int(kv), 0, ptr(out[qo:]), C.int(a.D))
		}
	}
	return out
}
