//go:build sarafm

package main

/*
#cgo CFLAGS: -DACCELERATE_NEW_LAPACK
#cgo LDFLAGS: -framework Accelerate
#include <Accelerate/Accelerate.h>
*/
import "C"
import "math"

// Chunked causal prefill and an incremental decode step for the RAM test.
// Retain rotated keys and values as BF16, including the current chunk.
type storedKV struct {
	architecture
	capacity, used       int
	buf                  []uint16
	keys, values, scores []float32
}

func newKV(a architecture, capacity int) *storedKV {
	n := capacity * a.Head * a.KV
	return &storedKV{architecture: a, capacity: capacity, buf: make([]uint16, 2*a.Layers*n), keys: make([]float32, n), values: make([]float32, n), scores: make([]float32, 128*capacity)}
}
func asBF16(x float32) uint16 {
	b := math.Float32bits(x)
	return uint16((b + 0x7fff + (b >> 16 & 1)) >> 16)
}
func (s *storedKV) position(x []float32, heads int) {
	half := s.Head / 2
	for i := 0; i < len(x)/(s.Head*heads); i++ {
		for j := range half {
			sn, cs := math.Sincos(float64(s.used+i) * math.Pow(s.Theta, -float64(j)/float64(half)))
			si, co := float32(sn), float32(cs)
			for h := range heads {
				o := (i*heads+h)*s.Head + j
				a, b := x[o], x[o+half]
				x[o], x[o+half] = a*co-b*si, a*si+b*co
			}
		}
	}
}
func (s *storedKV) cacheAttention(l int, q, k, v []float32) []float32 {
	n, d := len(q)/s.D, s.Head*s.KV
	total := s.used + n
	require(n >= 1 && n <= 128 && total <= s.capacity && l >= 0 && l < s.Layers, "KV range")
	s.position(q, s.H)
	s.position(k, s.KV)
	offset := 2 * l * s.capacity * d
	keyBuf := s.buf[offset : offset+total*d]
	offset += s.capacity * d
	valBuf := s.buf[offset : offset+total*d]
	for j := range k {
		keyBuf[s.used*d+j] = asBF16(k[j])
		valBuf[s.used*d+j] = asBF16(v[j])
	}
	for j := range keyBuf {
		s.keys[j] = bf(keyBuf[j])
		s.values[j] = bf(valBuf[j])
	}
	output := make([]float32, len(q))
	score := s.scores[:n*total]
	for h := range s.H {
		query := h * s.Head
		key := (h / (s.H / s.KV)) * s.Head
		C.cblas_sgemm(C.CblasRowMajor, C.CblasNoTrans, C.CblasTrans, C.int(n), C.int(total), C.int(s.Head), C.float(1/math.Sqrt(float64(s.Head))), ptr(q[query:]), C.int(s.D), ptr(s.keys[key:]), C.int(d), 0, ptr(score), C.int(total))
		for i := range n {
			count := s.used + i + 1
			row := score[i*total : (i+1)*total]
			part := row[:count]
			mx := part[0]
			for _, x := range part {
				mx = max(mx, x)
			}
			den := 0.
			for j, x := range part {
				e := math.Exp(float64(x - mx))
				den += e
				part[j] = float32(e)
			}
			for j := range part {
				part[j] /= float32(den)
			}
			clear(row[count:])
		}
		C.cblas_sgemm(C.CblasRowMajor, C.CblasNoTrans, C.CblasNoTrans, C.int(n), C.int(s.Head), C.int(total), 1, ptr(score), C.int(total), ptr(s.values[key:]), C.int(d), 0, ptr(output[query:]), C.int(s.D))
	}
	return output
}
func (s *storedKV) advance(base *weights, ids []int, last bool) []float32 {
	w := *base
	x := w.embeddings(ids)
	for l := range w.Layers {
		w.attention = func(_ []int, q, k, v []float32) []float32 { return s.cacheAttention(l, q, k, v) }
		w.block(l, x, []int{0, len(ids)})
	}
	s.used += len(ids)
	if !last {
		return nil
	}
	return w.linear(head, w.norm("model.norm", x[len(x)-w.D:]), w.D, w.V)
}
