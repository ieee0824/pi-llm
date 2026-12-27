//go:build ignore

package main

import (
	"math/rand/v2"
	"testing"
)

func TestLossless(t *testing.T) {
	rng := rand.New(rand.NewPCG(524, 73))
	for k := range 50000 {
		start := rng.IntN(240)
		var x scales
		for j := range x {
			sign := uint32(rng.IntN(2)) << 31
			x[j] = sign | uint32(start+rng.IntN(16))<<23 | (rng.Uint32() & 0x7fffff)
		}
		if k == 0 {
			x = scales{0, 0x80000000, 0x7fffff, 0x807fffff, 1, 0x80000001, 0x07ffffff, 0x87ffffff}
		}
		off := bucket([]scales{x})
		if off == literal {
			t.Fatal("compact")
		}
		data := encode(nil, x, off)
		got, tail := decode(data, off)
		if got != x || len(tail) != 0 || len(data) != 7 {
			t.Fatal(k)
		}
	}
}
func TestOutlier(t *testing.T) {
	x := scales{0, 0x08000000, 0x80700000, 0x7f7fffff}
	h := bucket([]scales{x})
	if h != literal {
		t.Fatal("missing escape")
	}
	data := encode(nil, x, h)
	got, tail := decode(data, h)
	if got != x || len(tail) != 0 || len(data) != 8 {
		t.Fatal("literal")
	}
	if round64(48) != 64 || round64(256) != 256 || round64(257) != 320 {
		t.Fatal("alignment")
	}
}
