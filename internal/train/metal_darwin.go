//go:build darwin && cgo && metal

package train

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework Metal
#include "bridge.h"
*/
import "C"
import (
	_ "embed"
	"fmt"
	"math"
	"unsafe"
)

//go:embed train.metal
var shaders string

type instruction = C.Instruction

func op(name string, n int, args ...int) instruction {
	var v instruction
	if len(name) >= len(v.name) {
		panic("Metal kernel name too long")
	}
	for j := range name {
		v.name[j] = C.char(name[j])
	}
	v.threads = C.uint32_t(n)
	for j, a := range args {
		v.args[j] = C.uint32_t(a)
	}
	return v
}

type metalDevice struct {
	mode   sweepMode
	handle unsafe.Pointer
	*graph
	mem []float32
}

func newMetal(c config, s shape) (accelerator, error) {
	if s.kind == "phrase" || c.Names != "" {
		return nil, fmt.Errorf("Metal does not support phrase or --names")
	}
	src := C.CString(shaders)
	defer C.free(unsafe.Pointer(src))
	var msg [2048]C.char
	h := C.metalOpen(src, &msg[0])
	if h == nil {
		return nil, fmt.Errorf("%s", C.GoString(&msg[0]))
	}
	return &metalDevice{handle: h, mode: trimmedSweep}, nil
}

func (gpu *metalDevice) close() { C.metalClose(gpu.handle) }

func (gpu *metalDevice) batch(m *model, batch []example, warm int, res *metrics) error {
	n := 1
	for _, x := range batch {
		n = max(n, len(x.ids)-1)
	}
	if err := gpu.prepare(m, len(batch), n, warm, pixelCodec{}); err != nil {
		return err
	}
	a := gpu.mem
	for i := range gpu.rows {
		a[gpu.labels+i] = -1
	}
	for i, x := range batch {
		for j := 0; j+1 < len(x.ids); j++ {
			a[gpu.ids+i*n+j] = float32(x.ids[j])
		}
		for _, j := range x.targets {
			a[gpu.labels+i*n+j-1] = float32(x.ids[j])
		}
	}
	if err := gpu.dispatch(m, true); err != nil {
		return err
	}
	for i := range gpu.rows {
		if a[gpu.labels+i] >= 0 {
			res.n++
			res.loss += float64(a[gpu.losses+i])
			res.hits += int(a[gpu.hits+i])
		}
	}
	return nil
}

func (gpu *metalDevice) prepare(m *model, batch, n, warm int, c pixelCodec) error {
	var msg [2048]C.char
	if gpu.graph == nil || n != gpu.length || warm != gpu.warm || gpu.rows != batch*n || gpu.pixelMode != c.Mode || gpu.loop != c.Loop || gpu.query != m.query || gpu.shape != m.shape {
		var g *graph
		if c.Mode == "" {
			g = plan(m, batch, n, warm, gpu.mode)
		} else {
			g = pixelPlan(m, batch, n, c)
		}
		if g.size > 1<<29 {
			return fmt.Errorf("Metal arena exceeds 2 GiB, reduce --batch or --tokens")
		}
		gpu.graph = nil
		ptr := C.metalAllocate(gpu.handle, C.size_t(g.size*4), &msg[0])
		if ptr == nil {
			return fmt.Errorf("%s", C.GoString(&msg[0]))
		}
		gpu.mem = unsafe.Slice((*float32)(unsafe.Pointer(ptr)), g.size)
		gpu.graph = g
	}
	a := gpu.mem
	clear(a)
	for k, v := range gpu.weights {
		copy(a[v.x:], m.w[k].x)
	}
	for t := range n {
		for j := 0; j < m.h; j += 2 {
			s, c := math.Sincos(float64(t) * math.Pow(10000, -float64(j)/float64(m.h)))
			p := gpu.angles + t*m.h + j
			a[p], a[p+1] = float32(c), float32(s)
		}
	}

	return nil
}

func (gpu *metalDevice) dispatch(m *model, train bool) error {
	var msg [2048]C.char
	a := gpu.mem
	count := len(gpu.forward)
	if !train {
		count = gpu.inferenceEnd
	}
	if C.metalRun(gpu.handle, &gpu.forward[0], C.size_t(count), &msg[0]) == 0 {
		return fmt.Errorf("%s", C.GoString(&msg[0]))
	}
	if !train {
		return nil
	}
	for k, v := range gpu.weights {
		copy(m.w[k].g, a[v.g:v.g+v.n])
	}

	return nil
}
