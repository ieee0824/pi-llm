//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -DACCELERATE_NEW_LAPACK
#cgo LDFLAGS: -framework Accelerate
#include <Accelerate/Accelerate.h>
*/
import "C"
import "unsafe"

func product(x, w, y []float32, n, m, k int) {
	p := func(s []float32) *C.float { return (*C.float)(unsafe.Pointer(&s[0])) }
	C.cblas_sgemm(C.CblasRowMajor, C.CblasNoTrans, C.CblasTrans, C.int(n), C.int(m), C.int(k), 1, p(x), C.int(k), p(w), C.int(k), 0, p(y), C.int(m))
}
