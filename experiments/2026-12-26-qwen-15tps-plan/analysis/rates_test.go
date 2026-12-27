//go:build ignore

package main

import (
	"math"
	"testing"
)

func TestLogicalRates(t *testing.T) {
	if denseBytes != 223641600 || denseBytes != forwardBytes(5)+27525120 {
		t.Fatal("denseBytes")
	}
	g := statsGroup{answers: 2, s: map[string]int{"tokens": 12, "verified": 4, "decode_us": 800000, "d_ff": 300000, "d_down": 100000, "d_qkv": 50000, "d_out": 50000}}
	r := rates(g)
	if r.projMS != 50 || r.restMS != 30 || math.Abs(r.payload-134.18496) > 1e-9 || math.Abs(r.goal-2.0127744) > 1e-9 || math.Abs(r.required-134.18496/(1000./15-30)) > 1e-9 {
		t.Fatal(r)
	}
	g.s["decode_us"] = 1300000
	if !math.IsInf(rates(g).required, 1) {
		t.Error("impossible budget")
	}
}
