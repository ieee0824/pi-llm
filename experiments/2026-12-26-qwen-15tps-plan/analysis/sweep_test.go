//go:build ignore

package main

import (
	"fmt"
	"testing"
)

func TestSweepAccounting(t *testing.T) {
	if forwardBytes(1)/24 != 2580480 {
		t.Fatal("payload")
	}
	s := map[string]int{}
	for k, step := range sweepSteps {
		r := mirrorRow{48, 850, 860, 2000, 500, 600, 500, 500, 400, 5, 5, 48 * 192, 0}
		if step == 0 {
			r[1], r[2], r[3], r[11] = 990, 1000, 3000, 48*4608
		}
		if step == 3 {
			r[1] = 801
			r[2] = 809
		}
		if step == 1 {
			r[1] = 799
			r[2] = 810
		}
		for j, x := range r {
			s[fmt.Sprintf("z%d_%d", k, j)] = x
		}
	}
	v := sweepStats(s, 1, 1)
	if d := sweepBounds(v); d.low != 79.9 || d.high < 81.7 || d.high > 81.8 || d.fast != 6 || d.drift != 0 {
		t.Fatal(d)
	}
	for _, key := range []string{"z1_3", "z2_5", "z2_11", "z1_12", "z4_3", "z4_11", "z5_0"} {
		func() {
			old := s[key]
			defer func() {
				s[key] = old
				if recover() == nil {
					t.Errorf("accepted %s", key)
				}
			}()
			s[key]++
			sweepStats(s, 1, 1)
		}()
	}
	if measuredClock(0) || measuredClock(0xffffffff) || !measuredClock(450000000) {
		t.Fatal("clock handling")
	}
}
