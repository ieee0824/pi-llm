//go:build ignore

// Every extra QPU job streams the same 2,580,480 bytes. A normal
// gate also reads activations and writes more data. Each percentage
// is relative to a measured implementation, not a bus utilization.
package main

import (
	"fmt"
	"math"
)

var sweepSteps = [8]int{0, 12, 4, 1, 0, 6, 3, 2}

func sweepStats(s map[string]int, w, answers int) (v mirrorStudy) {
	check((w == 1 || w == 2) && answers > 0, "unexpected sweep dimensions")
	for k, step := range sweepSteps {
		r := &v[k]
		for j := range r {
			key := fmt.Sprintf("z%d_%d", (w-1)*8+k, j)
			count, ok := s[key]
			check(ok && count >= 0, "missing or negative sweep counter %s", key)
			r[j] = count
		}
		perJob := 192
		if step == 0 {
			perJob = 4608 * w
		}
		check(r[0] == 48*answers && r[1] > 0 && r[2] >= r[1] && r[3] > 0 && r[5] > 0 &&
			r[11] == perJob*r[0] && r[12] == 0, "sweep job/value checks failed at w=%d k=%d: %v", w, k, *r)
		ref := 1
		if step == 0 {
			ref = 0
		}
		check(r[3] == v[ref][3] && r[5] == v[ref][5], "different execution or TMU demand w=%d k=%d", w, k)
	}
	return
}

type sweepRange struct {
	fast             int
	low, high, drift float64
}

func sweepBounds(v mirrorStudy) sweepRange {
	shortest, fast := v[1][1], 1
	for k, step := range sweepSteps {
		if step == 0 {
			continue
		}
		shortest = min(shortest, v[k][1])
		if v[k][2] < v[fast][2] {
			fast = k
		}
	}
	a, b := v[0], v[4]
	return sweepRange{
		fast:  fast,
		low:   100 * ratio(shortest, max(a[2], b[2])),
		high:  100 * ratio(v[fast][2], min(a[1], b[1])),
		drift: 100 * math.Abs(ratio(a[2]-b[2], min(a[2], b[2]))),
	}
}

var sweepNames = [...]string{"gateA", "read768", "read256", "read64", "gateB", "read384", "read192", "read128"}

func sweepReport(rows []sample) {
	names := sweepNames
	checkDiagnostic(rows, "sweep")
	fmt.Println("pass\twidth\tkind\tjobs\tmin_us\tmax_us\texec_us\ttmu_us\tquads\ttex_miss\tl2_hit\tl2_miss\tic_miss\tuniform_miss\tcompared\tmismatch\tlogical_B\tmin_GB_s\tmax_GB_s\tfastest\tgate_min_pct\tgate_max_pct\tcontrols_pct")
	payload := forwardBytes(1) / 24
	for _, pass := range []int{1, 2, 0} {
		g := summarize(selectRows(rows, "sweep", "D", pass, 0))
		for w := 1; w <= 2; w++ {
			v := sweepStats(g.s, w, g.answers)
			d := sweepBounds(v)
			for k, x := range v {
				fmt.Printf("%d\t%d\t%s\t%d", pass, w, names[k], x[0])
				for i := 1; i <= 10; i++ {
					n := x[0]
					if i == 3 || i == 4 {
						n *= 3600
					}
					fmt.Printf("\t%.6f", ratio(x[i], n))
				}
				fmt.Printf("\t%d\t%d\t%d\t%.6f\t%.6f\t%s\t%.5f\t%.5f\t%.5f\n", x[11], x[12], payload, ratio(payload*x[0], 1000*x[2]), ratio(payload*x[0], 1000*x[1]), names[d.fast], d.low, d.high, d.drift)
			}
		}
	}
}
