//go:build ignore

package main

import (
	"fmt"
	"testing"
)

func TestBusAccounting(t *testing.T) {
	s := map[string]int{}
	for j, x := range []int{24, 2400, 2430, 24000, 1200, 30, 6, 12, 36, 0} {
		s[fmt.Sprintf("w1_3_%d", j)] = x
	}
	for k := 6; k < 12; k++ {
		for j, x := range []int{4, 400, 405, 4000, 200, 18, 30, 6, 4, 0, 0, 2, 1, 40} {
			s[fmt.Sprintf("b%d_%d", k, j)] = x
		}
	}
	v := trafficStats(s, 2, 1)
	if v.delta(3).eligible {
		t.Error("no slowdown")
	}
	v[5][1] += 15
	v[5][2] += 15
	v[5][4] += 10
	if d := v.delta(3); !d.eligible || d.stall <= 0 || d.low < 2 || d.high != 5 {
		t.Fatal(d)
	}
	v[0][9] = 1
	if v.delta(3).eligible {
		t.Error("late reader")
	}
	v[0][9] = 0
	v[3][2] += 5
	if v.delta(3).eligible {
		t.Error("quiet drift")
	}
	v[3][2] -= 5
	v[4][3]++
	if v.delta(3).eligible {
		t.Error("unmatched QPU work")
	}
	for _, key := range []string{"b6_0", "b7_10", "b8_9", "w1_3_7", "b11_1", "b11_13"} {
		func() {
			old := s[key]
			defer func() {
				s[key] = old
				if recover() == nil {
					t.Errorf("accepted %s", key)
				}
			}()
			s[key] += 10
			if key == "b11_13" {
				delete(s, key)
			}
			trafficStats(s, 2, 1)
		}()
	}
}
