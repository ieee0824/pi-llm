//go:build sarafm

package main

/*
#cgo CFLAGS: -DACCELERATE_NEW_LAPACK
#cgo LDFLAGS: -framework Accelerate
#include <Accelerate/Accelerate.h>
*/
import "C"
import "unsafe"

// The Mac evaluator is in Go and uses the system BLAS for FP32 GEMM.
func gemm(a tile, x, block, y []float32, n, k, m int) {
	beta := C.float(0)
	if a.col > 0 {
		beta = 1
	}
	C.cblas_sgemm(C.CblasRowMajor, C.CblasNoTrans, C.CblasTrans, C.int(n), C.int(a.m), C.int(a.k), 1,
		(*C.float)(unsafe.Pointer(&x[a.col])), C.int(k),
		(*C.float)(unsafe.Pointer(&block[0])), C.int(a.k), beta,
		(*C.float)(unsafe.Pointer(&y[a.row])), C.int(m))
}
