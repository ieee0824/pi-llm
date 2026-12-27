//go:build ignore

package main

import (
	"fmt"
	"testing"
)

func TestMirror(t *testing.T) {
	s := map[string]int{}
	for k := 8; k < 16; k++ {
		for j, x := range []int{48, 1000, 1002, 2000, 500, 600, 500, 500, 400, 5, 5, 48 * 9216, 0} {
			s[fmt.Sprintf("z%d_%d", k, j)] = x
		}
	}
	v := mirrorStats(s, 2, 1)
	if v.delta(6).eligible {
		t.Error("identical time")
	}
	v[6][1] = 900
	v[6][2] = 905
	v[6][4]--
	v[6][8]--
	if d := v.delta(6); !d.eligible || d.low != 9.5 {
		t.Fatal(d)
	}
	for _, j := range []int{2, 3, 4, 5, 8} {
		a := v
		a[4][j] += 100
		if j == 4 || j == 8 {
			a[4][j] -= 101
		}
		if a.delta(6).eligible {
			t.Errorf("counter %d", j)
		}
	}
	for _, name := range []string{"z8_0", "z12_12", "z13_11", "z15_1", "z15_10"} {
		func() {
			old := s[name]
			defer func() {
				s[name] = old
				if recover() == nil {
					t.Errorf("accepted %s", name)
				}
			}()
			s[name] += 100
			if name == "z15_10" {
				delete(s, name)
			}
			mirrorStats(s, 2, 1)
		}()
	}
}
