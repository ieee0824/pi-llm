//go:build ignore

package main

// Each diagnosis has matching proposals and outputs, four development
// questions and two passes of its control image.
// Validate each answer before aggregating counters across answers.
func checkDiagnostic(rows []sample, variant string) {
	control := "width5"
	if variant == "serial" {
		control = "concur"
	}
	routes := map[int][2]int{}
	seen := map[[3]int]bool{}
	for _, r := range rows {
		check(r.stage == "dev" && r.opt == "D" && (r.variant == control || r.variant == variant) &&
			(r.pass == 1 || r.pass == 2) && r.q >= 1 && r.q <= 4, "wrong %s input", variant)
		tag := [3]int{0, r.pass, r.q}
		if r.variant == variant {
			tag[0] = 1
		}
		check(!seen[tag], "duplicate %s row %v", variant, tag)
		seen[tag] = true
		g := summarize([]sample{r})
		u := [2]int{g.s["proposed"], g.s["verified"]}
		prev, ok := routes[r.q]
		check(!ok || prev == u, "proposal counts changed for q%d", r.q)
		routes[r.q] = u
		for w := 1; w <= 2; w++ {
			count := widthCount(g, w)
			if variant != "bus" {
				check(count >= 16, "insufficient %s data w=%d q=%d", variant, w, r.q)
			}
			widthJobs(g.s, w, 3, count)
			switch r.variant {
			case "bus":
				trafficStats(g.s, w, count)
			case "mirror":
				mirrorStats(g.s, w, 1)
			case "sweep":
				sweepStats(g.s, w, 1)
			case "concur", "serial":
				for k := 0; k < 3; k++ {
					widthJobs(g.s, w, k, count)
				}
			case "width5":
			default:
				panic("unknown diagnostic variant")
			}
		}
	}
	check(len(seen) == 16, "incomplete %s study, %d/16", variant, len(seen))
}
