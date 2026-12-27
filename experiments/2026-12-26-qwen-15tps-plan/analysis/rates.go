//go:build ignore

// Logical QW41 weights used by the five dense projections. This measures
// neither DRAM transactions nor AXI utilization. Keep the chosen speculation
// path and (in the last column) the time outside these regions fixed.
package main

import (
	"fmt"
	"math"
)

const denseBytes = 24 * 896 * (3*4864 + 1152 + 896) * 20 / 32

type projectionRates struct {
	payload, projMS, restMS, total, scope, goal, required float64
}

func rates(g statsGroup) projectionRates {
	s := g.s
	n, c := g.steps(), g.calls()
	elapsed := s["decode_us"]
	projected := s["d_ff"] + s["d_down"] + s["d_qkv"] + s["d_out"]
	check(n > 0 && c > 0 && c <= n && n <= 2*c && projected > 0 && elapsed >= projected, "invalid work, %d calls %d positions %d/%d us", c, n, projected, elapsed)
	w := float64(denseBytes) * ratio(c, n) * 1e-6
	p, r := .001*ratio(projected, n), .001*ratio(elapsed-projected, n)
	goal := w * 15 / 1000
	residual := 1000./15 - r
	required := math.Inf(1)
	if residual > 0 {
		required = w / residual
	}
	return projectionRates{w, p, r, w / (p + r), w / p, goal, required}
}

func rateReport(rows []sample) {
	fmt.Println("variant\topt\tpass\tanswers\tsteps\tcalls\tdense_B_call\tdense_MB_step\tproj_ms_step\tother_ms_step\tlogical_GB_s\tproj_GB_s\tgoal_GB_s\tgoal_proj_GB_s")
	for _, v := range groupNames(rows) {
		for _, opt := range []string{"A", "D"} {
			for _, pass := range []int{1, 2, 3, 4, 0} {
				g := summarize(selectRows(rows, v, opt, pass, 0))
				if g.answers == 0 {
					continue
				}
				r := rates(g)
				fmt.Printf("%s\t%s\t%d\t%d\t%d\t%d\t%d\t%.6f\t%.6f\t%.6f\t%.6f\t%.6f\t%.6f\t%.6f\n", v, opt, pass, g.answers, g.steps(), g.calls(), denseBytes, r.payload, r.projMS, r.restMS, r.total, r.scope, r.goal, r.required)
			}
		}
	}
}
