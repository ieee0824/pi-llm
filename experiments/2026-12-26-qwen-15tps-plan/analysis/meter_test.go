//go:build ignore

package main

import (
	"fmt"
	"testing"
)

func TestMeterRun(t *testing.T) {
	var rows []sample
	for _, v := range []string{"tuned", "meter"} {
		for pass := 1; pass <= 2; pass++ {
			for q := 1; q <= 4; q++ {
				for _, c := range []string{"A", "D"} {
					s := map[string]int{"proposed": 20 + q, "verified": 7}
					if v == "meter" {
						s["r00n"] = 10
					}
					rows = append(rows, sample{variant: v, stage: "dev", opt: c, pass: pass, q: q, answer: answer{s: s}})
				}
			}
		}
	}
	checkMeter(rows)
	expectReject(t, func() { checkMeter(rows[1:]) })
	rows[20].s["verified"]++
	expectReject(t, func() { checkMeter(rows) })
	rows[20].s["verified"]--
	rows[20].s["f000"] = 0
	expectReject(t, func() { checkMeter(rows) })
}

func TestMeterCrossing(t *testing.T) {
	// 63 singles, one pair, 62 failures, one pair, final single.
	s := map[string]int{"proposed": 64, "verified": 2, "one_us": 640, "miss_us": 620, "pair_us": 20, "decode_us": 1280}
	a := answer{s: s, rows: make([]record, 131)}
	for i, bin := range [3][3]int{{63, 0, 1}, {0, 62, 1}, {1, 0, 0}} {
		for k, n := range bin {
			tag := fmt.Sprintf("r%d%d", i, k)
			s[tag+"n"] = n
			s[tag+"t"] = n * 10
		}
	}
	if verifyPrices(a, "test") != [3]int{64, 62, 2} {
		t.Fatal("wrong counts")
	}
	s["decode_us"]++
	expectReject(t, func() { verifyPrices(a, "gap") })
	s["decode_us"]--
	s["r00n"] -= 2
	s["r00t"] -= 20
	s["r20n"] += 2
	s["r20t"] += 20
	expectReject(t, func() { verifyPrices(a, "displaced") })
}
