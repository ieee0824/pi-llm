//go:build sarafm

package main

import (
	"bytes"
	"math/rand/v2"
	"testing"
)

func TestANS(t *testing.T) {
	rng := rand.New(rand.NewPCG(23, 12))
	for _, n := range []int{1, 3, 32, 1234, 123456} {
		for _, alphabet := range []int{1, 2, 15, 128, 256} {
			in := make([]byte, n)
			for j := range in {
				in[j] = byte(rng.IntN(alphabet))
			}
			if n > 200 {
				clear(in[:n/2])
			}
			out := make([]byte, n)
			b := compressBytes(nil, in)
			if len(expandBytes(b, out)) != 0 || !bytes.Equal(in, out) {
				t.Fatalf("ANS n=%d alphabet=%d", n, alphabet)
			}
		}
	}
}
func TestBlocks(t *testing.T) {
	const m, k = 48, 128
	rng := rand.New(rand.NewPCG(5, 8))
	w := make([]float32, m*k)
	for i := range w {
		w[i] = float32(rng.IntN(15) - 7)
	}
	clear(w[:k])
	w[3] = 7
	for r := 2; r < m; r++ {
		if r%5 == 0 {
			continue
		}
		for j := range k {
			w[r*k+j] = w[(r-1)*k+j]
			if r%2 == 0 {
				w[r*k+j] *= -1
			}
			if r%3 == 0 {
				w[r*k+j] *= 2
			}
		}
		if r%4 != 0 {
			w[r*k+r] = 1
		}
	}
	raw, q, _ := project(w, m, k, true)
	for _, parents := range []bool{false, true} {
		s := stats{}
		b := encodeBlocks(q, parents, &s)
		if !bytes.Equal(raw, decodeBlocks(b, m, k).native()) || s.SparseGroups != 4 || parents != (s.ParentGroups != 0) {
			t.Fatalf("patch roundtrip %+v", s)
		}
	}
	if !bytes.Equal(raw, unpeak(peakDense(q), m, k).native()) {
		t.Fatal("peak")
	}
	for _, g := range []bool{false, true} {
		raw, q, _ := project(w, m, k, g)
		if !bytes.Equal(raw, unentropy(entropy(q), m, k, q.width).native()) {
			t.Fatal("ans")
		}
	}
}
func TestStats(t *testing.T) {
	raw := make([]byte, 4*64*2)
	q := blank(4, 64, 32)
	for i := range q.codes {
		v := uint16(0x3f80)
		q.codes[i] = 15
		if i/64 == 2 {
			v = 0x4000
		}
		if i/64 == 3 {
			v = 0
			q.codes[i] = 8
		}
		q.peaks[i/32] = v
		le.PutUint16(raw[i*2:], v)
	}
	s := stats{}
	inspect(raw, q, &s)
	if s.BFDupRows != 1 || s.BFDupGroups != 2 || s.QDupGroups != 2 || s.CodeDupGroups != 4 || s.CodeDupRows != 2 || s.QDupRows != 1 || s.QDupCols != 63 || s.BFDupCols != 63 || s.BFZero != 64 || s.BFZeroGroups != 2 || s.QZeroGroups != 2 || s.BFZeroRows != 1 {
		t.Fatalf("statistics %+v", s)
	}
}
