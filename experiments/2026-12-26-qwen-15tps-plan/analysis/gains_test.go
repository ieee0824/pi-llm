//go:build ignore

package main

import (
	"math"
	"testing"
)

func TestSavingAccounts(t *testing.T) {
	group := func(calls, ms int) statsGroup {
		s := map[string]int{"tokens": 11, "decode_us": ms * 1000, "verified": 10 - calls}
		for _, k := range decodeParts {
			s[k] = 0
		}
		s["d_ff"] = ms * 800
		s["d_down"] = ms * 100
		return statsGroup{s: s, answers: 1}
	}
	a := group(8, 800)
	for _, tc := range []struct {
		calls, ms    int
		price, count float64
	}{
		{8, 720, 8, 0}, {6, 600, 0, 20}, {6, 540, 7, 19}, {9, 990, -8.5, -10.5},
	} {
		z := splitSaving(a, group(tc.calls, tc.ms))
		if math.Abs(z.price-tc.price) > 1e-10 || math.Abs(z.count-tc.count) > 1e-10 || math.Abs(z.parts[0]-.8*z.total) > 1e-10 || math.Abs(z.parts[8]-.1*z.total) > 1e-10 {
			t.Fatal(tc, z)
		}
	}
	b := group(7, 600)
	b.s["d_top"] = 70000
	expectReject(t, func() { splitSaving(a, b) })
	expectReject(t, func() { splitSaving(a, group(4, 500)) })
	delete(b.s, "d_top")
	expectReject(t, func() { splitSaving(a, b) })
}
