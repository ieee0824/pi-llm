//go:build ignore

// Mirror runs an extra GPU job and checks it against the ordinary
// calculation. The control with 12 distinct weight addresses also runs
// inside the diagnostic firmware. Its normal decode times are not used
// as an estimate of the speedup from hypothetical weight sharing.
package main

import (
	"fmt"
	"math"
)

type mirrorRow [13]int
type mirrorStudy [8]mirrorRow

func mirrorStats(s map[string]int, w, answers int) (v mirrorStudy) {
	check((w == 1 || w == 2) && answers > 0, "unexpected mirror dimensions")
	for k := range v {
		r := &v[k]
		for j := range r {
			key := fmt.Sprintf("z%d_%d", (w-1)*8+k, j)
			count, ok := s[key]
			check(ok && count >= 0, "missing or negative mirror counter %s", key)
			r[j] = count
		}
		check(r[0] == 48*answers && r[1] > 0 && r[2] >= r[1] && r[3] > 0 && r[5] > 0 &&
			r[11] == 4608*w*r[0] && r[12] == 0, "mirror job or value check failed at w=%d k=%d: %v", w, k, *r)
	}
	return
}

type mirrorDelta struct {
	low, drift, tmu, l2 float64
	matched, eligible   bool
}

func (v mirrorStudy) delta(k int) mirrorDelta {
	a, b, r := v[0], v[4], v[k]
	lo := min(a[1], b[1])
	d := mirrorDelta{
		low:     100 * ratio(lo-r[2], lo),
		drift:   100 * math.Abs(ratio(a[2]-b[2], min(a[2], b[2]))),
		tmu:     ratio(min(a[4], b[4])-r[4], r[0]*3600),
		l2:      ratio(min(a[8], b[8])-r[8], r[0]),
		matched: a[3] == b[3] && a[3] == r[3] && a[5] == b[5] && a[5] == r[5],
	}
	d.eligible = d.matched && d.tmu > 0 && d.l2 > 0 && d.low > max(2., 2*d.drift)
	return d
}

func mirrorReport(rows []sample) {
	names := []string{"fullA", "mod6", "mod4", "mod3", "fullB", "mod2", "same", "div4"}
	distinct := []int{12, 6, 4, 3, 12, 2, 1, 3}
	checkDiagnostic(rows, "mirror")
	fmt.Println("pass\twidth\tkind\tdistinct\tjobs\tmin_us\tmax_us\texec_us\ttmu_us\tquads\ttex_miss\tl2_hit\tl2_miss\tic_miss\tuniform_miss\tcompared\tmismatch\tlo_save_pct\tcontrols_pct\ttmu_save_us\tl2_miss_save\tmatched\tpasses_rule")
	for _, pass := range []int{1, 2, 0} {
		g := summarize(selectRows(rows, "mirror", "D", pass, 0))
		for w := 1; w <= 2; w++ {
			v := mirrorStats(g.s, w, g.answers)
			for k, x := range v {
				fmt.Printf("%d\t%d\t%s\t%d\t%d", pass, w, names[k], distinct[k], x[0])
				for i := 1; i <= 10; i++ {
					n := x[0]
					if i == 3 || i == 4 {
						n *= 3600
					}
					fmt.Printf("\t%.6f", ratio(x[i], n))
				}
				d := v.delta(k)
				fmt.Printf("\t%d\t%d\t%+.5f\t%.5f\t%+.5f\t%+.5f\t%t\t%t\n", x[11], x[12], d.low, d.drift, d.tmu, d.l2, d.matched, d.eligible)
			}
		}
	}
}
