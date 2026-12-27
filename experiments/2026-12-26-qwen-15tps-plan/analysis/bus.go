//go:build ignore

// Read the six interleaved ARM traffic treatments within each answer.
// The independently sampled width totals must reconcile exactly. These
// GPU events are not direct measurements of the AXI or DRAM bus.
package main

import (
	"fmt"
	"math"
)

type busRow [14]int
type busStudy [6]busRow

func trafficStats(s map[string]int, width, calls int) (study busStudy) {
	jobs := widthJobs(s, width, 3, calls)
	var total busRow
	for k := range study {
		v := &study[k]
		for j := range v {
			key := fmt.Sprintf("b%d_%d", 6*(width-1)+k, j)
			x, ok := s[key]
			check(ok && x >= 0, "missing or invalid %s", key)
			v[j] = x
			total[j] += x
		}
		check(v[0] == 4*calls && v[1] > 0 && v[1] <= v[2] && v[3] > 0 &&
			v[9] <= v[0] && v[10] == 0, "invalid ARM injection w=%d k=%d calls=%d: %v", width, k, calls, *v)
	}
	for a, b := range []int{0, 1, 2, 3, 4, -1, 12, 11, 7} {
		if b >= 0 {
			check(jobs[a] == total[b], "w=%d counter %d, width=%d bus=%d", width, a, jobs[a], total[b])
		}
	}
	return
}

type busDelta struct {
	low, high, quiet, stall float64
	eligible                bool
}

func (v busStudy) delta(i int) busDelta {
	hot, seq := v[i+1], v[i+2]
	// The measured upper bound includes host polling. A late reader
	// might delay that poll, so it invalidates a causal claim.
	d := busDelta{
		low:   100 * ratio(seq[1]-hot[2], hot[2]),
		high:  100 * ratio(seq[2]-hot[1], hot[1]),
		quiet: 100 * math.Abs(ratio(v[0][2]-v[3][2], v[0][2])),
		stall: ratio(seq[4]-hot[4], 3600*hot[0]),
	}
	d.eligible = d.low > math.Max(0.5, 2*d.quiet) && d.stall > 0 && hot[3] == seq[3]
	for _, x := range v {
		if x[9] != 0 {
			d.eligible = false
		}
	}
	return d
}

func busReport(rows []sample) {
	checkDiagnostic(rows, "bus")
	fmt.Println("pass\twidth\tkind\tjobs\tmin_us\tmax_us\texec_us\ttmu_us\ttex_miss\tl2_hit\tl2_miss\tarm_us\tlate\tuniform_miss\tic_miss\tquads\tlo_pct\thi_pct\tquiet_diff_pct\ttmu_diff_us\tpasses_rule")
	names := []string{"quiet16", "hot16", "seq16", "quiet64", "hot64", "seq64"}
	for _, pass := range []int{1, 2, 0} {
		g := summarize(selectRows(rows, "bus", "D", pass, 0))
		for w := 1; w <= 2; w++ {
			v := trafficStats(g.s, w, widthCount(g, w))
			for k, x := range v {
				fmt.Printf("%d\t%d\t%s\t%d", pass, w, names[k], x[0])
				for _, i := range []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 11, 12, 13} {
					n := x[0]
					if i == 9 {
						fmt.Printf("\t%d", x[i])
						continue
					}
					if i == 3 || i == 4 {
						n *= 3600
					}
					fmt.Printf("\t%.6f", ratio(x[i], n))
				}
				if k%3 == 2 {
					d := v.delta(k - 2)
					fmt.Printf("\t%+.5f\t%+.5f\t%.5f\t%+.5f\t%t\n", d.low, d.high, d.quiet, d.stall, d.eligible)
				} else {
					fmt.Println("\t-\t-\t-\t-\t-")
				}
			}
		}
	}
}
