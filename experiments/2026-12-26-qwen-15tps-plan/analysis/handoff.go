//go:build ignore

package main

import "fmt"

// Only the ARM work using the previous panel's output moves. Width
// counters 0..3 are private to the two H26 diagnostic images.
func panelCosts(v statsGroup, w int) (jobs [5]measuredJobs) {
	calls := widthCount(v, w)
	for i := 0; i < 4; i++ {
		jobs[i] = widthJobs(v.s, w, i, calls)
		for j, x := range jobs[i] {
			jobs[4][j] += x
		}
	}
	return
}

func handoffReport(rows []sample) {
	checkDiagnostic(rows, "serial")
	fmt.Println("pass\twidth\tpanel\tcalls\tjobs\tparallel_lo_ms\tparallel_hi_ms\tserial_lo_ms\tserial_hi_ms\texec_ms\tserial_exec_ms\ttmu_ms\tserial_tmu_ms\ttmu_saved_ms\tidle_ms\tserial_idle_ms\tl2_miss_k\tserial_l2_miss_k\tsame_exec\tdecode_penalty_pct\tpasses_rule")
	for _, pass := range []int{1, 2, 0} {
		a := summarize(selectRows(rows, "concur", "D", pass, 0))
		b := summarize(selectRows(rows, "serial", "D", pass, 0))
		penalty := 100 * (ratio(b.s["decode_us"], a.s["decode_us"]) - 1)
		for w := 1; w <= 2; w++ {
			par, ser := panelCosts(a, w), panelCosts(b, w)
			c := widthCount(a, w)
			check(widthCount(b, w) == c, "widths changed")
			us := func(x int) float64 { return ratio(x, 1000*c) }
			ticks := func(x int) float64 { return ratio(x, 3600000*c) }
			matched := true
			for i, name := range []string{"gate_1536", "gate_3072", "up_3072", "up_1536", "all"} {
				x, y := par[i], ser[i]
				same := x[3] == y[3]
				matched = matched && same
				if i == 4 {
					same = matched
				}
				saved := ticks(x[4] - y[4])
				fmt.Printf("%d\t%d\t%s\t%d\t%d", pass, w, name, c, x[0])
				for _, z := range []float64{us(x[1]), us(x[2]), us(y[1]), us(y[2]), ticks(x[3]), ticks(y[3]), ticks(x[4]), ticks(y[4]), saved, ticks(x[5]), ticks(y[5]), us(x[8]), us(y[8])} {
					fmt.Printf("\t%.6f", z)
				}
				fmt.Printf("\t%t\t%+.5f", same, penalty)
				if i == 4 {
					fmt.Printf("\t%t\n", same && saved >= 0.2 && penalty >= 1)
				} else {
					fmt.Println("\t-")
				}
			}
		}
	}
}
