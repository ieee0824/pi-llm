//go:build ignore

// Fixed-width, lossless FP32 scale compression for the eight-slot main
// panels of QW41 gate/up. Input is the original packed file, before its
// in-RAM permutation into panels. No activation or weight is rounded.
package main

import (
	"crypto/sha256"
	"fmt"
	"math/bits"
	"os"
	"slices"
	"strings"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

const (
	slots            = 8
	rows             = 192
	groups           = q.D / q.G
	panels           = 3
	panelRows        = rows * slots
	vectors          = rows * groups * panels
	literal          = 255
	gap       uint32 = 0x78000000
)

type scales [slots]uint32

func bucket(xs []scales) byte {
	if len(xs) == 0 {
		panic("empty bucket")
	}
	lo, hi := uint32(255), uint32(0)
	for _, x := range xs {
		for _, v := range x {
			exponent := (v >> 23) & 255
			if exponent == 255 {
				panic("nonfinite scale")
			}
			lo = min(lo, exponent)
			hi = max(hi, exponent)
		}
	}
	if hi-lo > 15 {
		return literal
	}
	return byte(lo)
}
func encode(dst []uint32, v scales, start byte) []uint32 {
	if start == literal {
		return append(dst, v[:]...)
	}
	origin := uint32(start) << 23
	for i, s := range v {
		v[i] = s - origin
		if v[i]&gap != 0 {
			panic("unencodable exponent")
		}
	}
	last := bits.RotateLeft32(v[7], 1)
	for j := range 7 {
		dst = append(dst, v[j]|(last&15)<<27)
		last >>= 4
	}
	return dst
}
func decode(src []uint32, start byte) (scales, []uint32) {
	if start == literal {
		return scales(src[:8]), src[8:]
	}
	origin := uint32(start) << 23
	var v scales
	var acc uint32
	for j, w := range src[:7] {
		v[j] = (w &^ gap) + origin
		acc = (acc >> 4) | (w & gap)
	}
	// LSB of the transposed eighth word is the sign bit. After the
	// seven shifts the 28 payload bits occupy bit positions 3..30.
	v[7] = bits.RotateLeft32(acc, -4) + origin
	return v, src[7:]
}
func source(data []byte, t q.Tensor) []scales {
	if t.Rows != q.F || t.Cols != q.D || t.Scales != t.Off+t.Rows*t.Cols/2 {
		panic("unexpected tensor")
	}
	var a []scales
	for panel := range panels {
		for g := range groups {
			for row := range rows {
				var v scales
				for s := range slots {
					r := panel*panelRows + s*rows + row
					from := t.Scales + 4*(r*groups+g)
					v[s] = q.LE.Uint32(data[from:])
				}
				a = append(a, v)
			}
		}
	}
	return a
}

type stats struct {
	matrices, units, compact, eligible, words, payload, transform int
}

func (s *stats) add(x stats) {
	s.matrices += x.matrices
	s.units += x.units
	s.compact += x.compact
	s.eligible += x.eligible
	s.words += x.words
	s.payload += x.payload
	s.transform += x.transform
}
func analyze(data []scales, n int) stats {
	if len(data) != vectors || n <= 0 || vectors%n != 0 {
		panic("invalid unit")
	}
	s := stats{matrices: 1, words: len(data) * slots}
	var table []byte
	stream := make([]uint32, 0, s.words)
	for x := range slices.Chunk(data, n) {
		code := bucket(x)
		table = append(table, code)
		s.units++
		if code != literal {
			s.compact++
			s.eligible += len(x)
		}
		for _, v := range x {
			stream = encode(stream, v, code)
		}
	}
	s.payload = 4 * len(stream)
	// bytes of scales, not the unchanged 4-bit coefficients.
	if len(stream) != s.words-s.eligible {
		panic("encoded size")
	}
	// Decode exclusively from the stream and the 1-byte metadata per unit.
	for i, v := range data {
		z, tail := decode(stream, table[i/n])
		if z != v {
			panic("bit mismatch")
		}
		s.transform += slots
		stream = tail
	}
	if len(stream) != 0 || s.words != s.transform {
		panic("decoded size")
	}
	return s
}
func round64(n int) int { return (n + 63) &^ 63 }
func (s stats) show(label, name string) {
	header := round64(s.units)
	raw := s.words * 4
	saved := raw - s.payload - header
	// 12 simultaneous workers x 16 lanes consume one scale word per slot.
	// The allowance represents a serial cost equal to saved DRAM time,
	// not the limit when that cost can overlap another bottleneck.
	perWorker := float64(s.eligible) / rows
	var b strings.Builder
	for _, gb := range []float64{3, 3.4} {
		ms := float64(saved) / 1e6 / gb
		issues := 0.
		if perWorker > 0 {
			issues = ms * 75000 / perWorker
		}
		fmt.Fprintf(&b, "\t%.6f\t%.3f", ms, issues)
	}
	fmt.Printf("%s\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%.5f%s\t0\n", label, name, s.matrices, s.units, s.compact, s.transform, raw, s.payload, header, saved, 100*float64(saved)/float64(5*raw), b.String())
}
func main() {
	if len(os.Args) != 2 {
		panic("pass model.sfm")
	}
	data, e := os.ReadFile(os.Args[1])
	if e != nil {
		panic(e)
	}
	if len(data) != q.Size || fmt.Sprintf("%x", sha256.Sum256(data)) != "a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf" {
		panic("wrong QW41")
	}
	fmt.Println("unit\ttensor\tmatrices\tunits\tcompact\tscales\traw\tpayload\theader64\tsaved\tsaved_main_pct\tms_3.0\tissues_3.0\tms_3.4\tissues_3.4\tmismatch")
	var totals [4]stats
	labels := []string{"matrix", "panel", "group", "lane"}
	for _, t := range q.Layout() {
		if !strings.Contains(t.Key, "mlp.gate_proj") && !strings.Contains(t.Key, "mlp.up_proj") {
			continue
		}
		x := source(data, t)
		for j, n := range []int{vectors, rows * groups, rows, 1} {
			s := analyze(x, n)
			s.show(labels[j], t.Key)
			totals[j].add(s)
		}
	}
	for j, t := range totals {
		if t.matrices != 2*q.L || t.words != 2*q.L*4608*groups {
			panic("coverage")
		}
		t.show(labels[j], "total")
	}
}
