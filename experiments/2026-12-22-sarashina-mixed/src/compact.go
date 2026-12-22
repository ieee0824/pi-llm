//go:build sarafm

package main

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"runtime/debug"
	"time"
)

const stripRows = 32

// All entropy streams stay in their original order. Decode the current
// tile to 1 byte per code, then expose only a strip of FP32 weights to BLAS.
// A caller must finish using a strip before the next callback.
type scratch struct {
	codes, lo, hi []byte
	work          []float32
}

func (s *scratch) count() int { return len(s.codes) + len(s.lo) + len(s.hi) + 4*len(s.work) }
func (s *scratch) expand(src []byte, a tile, g int, fn func(tile, []float32)) {
	if g == 0 {
		fn(a, a.weights(src, a.k))
		return
	}
	if g < 0 {
		g = a.k
	}
	stride := (a.k + g - 1) / g
	n := stride * a.m
	codes := s.codes[:a.k*a.m]
	lo, hi := s.lo[:n], s.hi[:n]
	src = expandBytes(src, codes)
	src = expandBytes(src, lo)
	src = expandBytes(src, hi)
	require(len(src) == 0, "trailing bytes in strip decoder")
	for from := 0; from < a.m; from += stripRows {
		rows := min(stripRows, a.m-from)
		floats := s.work[:rows*a.k]
		for i := range rows {
			for col := 0; col < a.k; col += g {
				index := (from+i)*stride + col/g
				sc := scale(uint16(lo[index]) | uint16(hi[index])<<8)
				m := min(g, a.k-col)
				off := i*a.k + col
				row := floats[off : off+m]
				code := codes[from*a.k+off : from*a.k+off+m]
				for j, b := range code {
					row[j] = sc * float32(int(b)-8)
				}
			}
		}
		fn(tile{a.row + from, a.col, rows, a.k}, floats)
	}
}
func (a *archive) compact() (w *weights, src []byte, temp int) {
	return a.stripSource(nil)
}
func (a *archive) stripSource(readBytes *int64) (w *weights, src []byte, temp int) {
	w = a.w
	var raw, buffer []byte
	if readBytes == nil {
		var err error
		raw, err = os.ReadFile(w.file.Name())
		check(err)
		require(len(raw) == int(a.bytes), "short model")
	}
	codes, peaks, work := 0, 0, 0
	largest := 0
	for _, list := range a.frames {
		for _, p := range list {
			largest = max(largest, p.size)
			if p.g == 0 {
				continue
			}
			t, g := p.a, p.g
			if g < 0 {
				g = t.k
			}
			codes = max(codes, t.k*t.m)
			peaks = max(peaks, t.m*((t.k+g-1)/g))
			work = max(work, t.k*stripRows)
		}
	}
	if readBytes != nil {
		buffer = make([]byte, largest)
	}
	s := scratch{make([]byte, codes), make([]byte, peaks), make([]byte, peaks), make([]float32, work)}
	w.source = func(key string, m, k int, fn func(tile, []float32)) {
		pieces := a.frames[key]
		w.validateShape(key, m, k)
		require(len(pieces) > 0, "no frames %s", key)
		for _, p := range pieces {
			t := p.a
			require(t.row+t.m <= m && t.col+t.k <= k, "shape %s", key)
			var data []byte
			if readBytes == nil {
				data = raw[p.pos : p.pos+int64(p.size)]
			} else {
				data = buffer[:p.size]
				n, err := w.file.ReadAt(data, p.pos)
				check(err)
				*readBytes += int64(n)
			}
			s.expand(data, t, p.g, fn)
		}
	}
	return w, raw, s.count() + len(buffer)
}

// CPU-side peak RSS for a real short forward pass, or an actual filled
// BF16 KV cache and one subsequent autoregressive step. The long prefix
// is an artificial memory test, never a quality benchmark.
func mem(args []string) {
	require(len(args) == 3, "mix mem name plain|strip|kv|stream capacity")
	name, mode, capacity := args[0], args[1], iOf(args[2])
	t := time.Now()
	a := quantized(path(name+".sfm"), 0)
	defer a.close()
	w := a.w
	d := data("pairs.tsv")
	var raw []byte
	var readBytes int64
	hasKV := mode == "kv" || mode == "stream"
	scratchBytes, kvBytes := 0, 0
	if mode != "plain" {
		require(mode == "strip" || hasKV, "invalid memory mode")
		require(capacity >= 0 && capacity <= 8192, "capacity")
		if hasKV {
			require(capacity >= 2, "empty cache")
			kvBytes = capacity * w.KV * w.Head * w.Layers * 4
		}
		if mode == "stream" {
			debug.SetMemoryLimit(int64(kvBytes) + (32 << 20))
			w, raw, scratchBytes = a.stripSource(&readBytes)
		} else {
			debug.SetMemoryLimit(a.bytes + int64(kvBytes) + (32 << 20))
			w, raw, scratchBytes = a.compact()
		}
	}
	fmt.Printf("name=%s mode=%s bytes=%d scratch=%d kv=%d go_limit=%d\n", name, mode, a.bytes, scratchBytes, kvBytes, debug.SetMemoryLimit(-1))
	if !hasKV {
		w.attention = w.fast
		small := subset(d, 0, 1)
		y := w.predict(small)
		file := path("memory", name+".f32")
		if mode == "plain" {
			check(os.WriteFile(file, rawFloats(y), 0644))
		} else {
			b, err := os.ReadFile(file)
			check(err)
			require(len(b) == len(y)*4, "different length")
			x := make([]float32, len(y))
			copy(rawFloats(x), b)
			maxAbs, same := 0., 0
			for j, f := range x {
				maxAbs = max(maxAbs, math.Abs(float64(f)-float64(y[j])))
			}
			for i := range small.Targets {
				a, b := i*w.V, (i+1)*w.V
				u, _ := normalize(x[a:b])
				v, _ := normalize(y[a:b])
				if u == v {
					same++
				}
			}
			fmt.Printf("compared_logits=%d max_abs_diff=%.9g same_top=%d/%d\n", len(y), maxAbs, same, len(small.Targets))
			require(maxAbs < 0.01 && same == len(small.Targets), "inconsistent strip logits")
		}
		top, z := normalize(y[:w.V])
		fmt.Printf("inputs=%d targets=%d first_top=%d first_nll=%.9g\n", len(small.Tokens), len(small.Targets), top, z-float64(y[small.Targets[0]]))
	} else {
		kv := newKV(w.architecture, capacity)
		seq := make([]int, capacity-1)
		for i := range seq {
			seq[i] = d.Tokens[i%len(d.Tokens)]
		}
		var next int
		for start := 0; start < len(seq); start += 128 {
			end := min(start+128, len(seq))
			last := end == len(seq)
			logits := kv.advance(w, seq[start:end], last)
			if last {
				next, _ = normalize(logits)
			}
		}
		before := readBytes
		decoded := kv.advance(w, []int{next}, true)
		fmt.Printf("prefill_read_bytes=%d decode_read_bytes=%d\n", before, readBytes-before)
		predicted, _ := normalize(decoded)
		require(kv.used == capacity, "cache length")
		fmt.Printf("cache_tokens=%d next=%d after_next=%d\n", kv.used, next, predicted)
		runtime.KeepAlive(kv)
	}
	runtime.KeepAlive(raw)
	fmt.Printf("seconds=%.3f\n", time.Since(t).Seconds())
}
func init() {
	actions["mem"] = func(args []string) { check(os.MkdirAll(path("memory"), 0755)); mem(args) }
}
