//go:build ignore

package main

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestImpact(t *testing.T) {
	var rows strings.Builder
	fmt.Fprintln(&rows, "pass\twidth\tkind\tjobs\tmin_us\tmax_us\t")
	for _, p := range []int{1, 2, 0} {
		for w := 1; w <= 2; w++ {
			for i, name := range sweepNames {
				base := w*100 + p
				if i == 1 {
					base -= 25
				}
				if i == 2 {
					base -= 26
				}
				hi := base + 1
				if i == 2 {
					hi += 5
				}
				fmt.Fprintf(&rows, "%d\t%d\t%s\t192\t%d\t%d\t0\t0\t0\t0\t0\t0\t0\t0\t0\t0\t2580480\t0\t0\tread768\t0\t0\t0\n", p, w, name, base, hi)
			}
		}
	}
	ref := gateRanges(rows.String())
	if ref != (gateReference{{{101, 103}, {201, 203}}, {{75, 78}, {175, 178}}}) {
		t.Fatal(ref)
	}
	g := statsGroup{answers: 1, s: map[string]int{"tokens": 11, "verified": 3, "proposed": 4}}
	if g.steps() != 10 || widthCount(g, 1) != 3 || widthCount(g, 2) != 4 {
		t.Fatal(g)
	}
	v := hypotheticalMS(g, ref[0])
	for _, c := range []struct{ want, got float64 }{
		{223641600.0 / 2580480 * (3*101 + 4*201) / 10000, v.lo},
		{223641600.0 / 2580480 * (3*103 + 4*203) / 10000, v.hi},
	} {
		if math.Abs(c.want-c.got) > 1e-10 {
			t.Error(c)
		}
	}
	for _, bad := range []string{"", "wrong", strings.Replace(rows.String(), "2580480", "2580481", 1), strings.Replace(rows.String(), "gateB", "gateA", 1)} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("broken read diagnostic accepted")
				}
			}()
			gateRanges(bad)
		}()
	}
}
