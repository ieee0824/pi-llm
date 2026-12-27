//go:build ignore

// Decode-only FFN jobs from qwen-widths. The QPU state counters are
// summed over the 12 QPUs. The min/max observations bracket the job,
// not separate intervals to add to execution or stall ticks.
package main

import "fmt"

var widthSlot = [5]int{10, 3, 4, 7, 5}
var widthName = [5]string{"gate_up_tail", "gate", "up", "down_tail", "down"}

type measuredJobs [10]int

// Count each QW41 scale and code once per forward, even with two
// query positions. This is the logical payload, not a DRAM event count.
func forwardBytes(panel int) int {
	if panel < len(traffic) {
		return traffic[panel] * 24 * 5 / 8
	}
	check(panel == len(traffic), "unknown panel %d", panel)
	total := 0
	for i := range traffic {
		total += forwardBytes(i)
	}
	return total
}

func widthJobs(s map[string]int, width, slot, calls int) (v measuredJobs) {
	check(calls > 0 && width >= 1 && width <= 2, "width=%d slot=%d calls=%d", width, slot, calls)
	for j := range v {
		k := fmt.Sprintf("w%d_%d_%d", width-1, slot, j)
		value, ok := s[k]
		check(ok && value >= 0, "missing or negative counter %s", k)
		v[j] = value
	}
	check(v[0] == 24*calls && v[2] >= v[1] && v[2] > 0 && v[3] > 0, "incomplete or inconsistent GPU samples at w%d_%d: %v for %d forwards", width-1, slot, v, calls)
	return
}

func widthCount(g statsGroup, width int) int {
	if width == 1 {
		return g.calls() - g.s["proposed"]
	}
	return g.s["proposed"]
}

func widthReport(rows []sample) {
	type usage struct{ n, hits int }
	routes := map[int]usage{}
	for _, r := range rows {
		check(r.stage == "dev" && r.opt == "D", "unexpected performance-counter study input")
		g := summarize([]sample{r})
		u := usage{g.s["proposed"], g.s["verified"]}
		prev, ok := routes[r.q]
		check(!ok || u == prev, "proposal counts changed for q%d", r.q)
		routes[r.q] = u
		for w := 1; w <= 2; w++ {
			for _, slot := range widthSlot {
				widthJobs(g.s, w, slot, widthCount(g, w))
			}
		}
	}
	fmt.Println("variant\tpass\twidth\tpart\tcalls\tjobs\tmin_ms\tmax_ms\texec_ms\ttmu_ms\tidle_ms\ttmu_exec_pct\tic_miss_k\tuniform_miss_k\tl2_miss_k\tvdw_ticks\ttmu_ms_token\tweights_B_call\tweights_GB_s_at_max")
	const tick = 1. / (300000 * 12)
	for _, name := range groupNames(rows) {
		for _, pass := range []int{1, 2, 0} {
			g := summarize(selectRows(rows, name, "D", pass, 0))
			check(g.answers == 4 || (pass == 0 && g.answers == 8), "missing answers in %s pass=%d", name, pass)
			for w := 1; w <= 2; w++ {
				n := widthCount(g, w)
				var total measuredJobs
				emit := func(index int, part string, v measuredJobs) {
					fmt.Printf("%s\t%d\t%d\t%s\t%d\t%d", name, pass, w, part, n, v[0])
					fmt.Printf("\t%.6f\t%.6f", ratio(v[1], n)/1000, ratio(v[2], n)/1000)
					for _, x := range v[3:6] {
						fmt.Printf("\t%.6f", tick*ratio(x, n))
					}
					fmt.Printf("\t%.4f", 100*ratio(v[4], v[3]))
					for _, x := range v[6:9] {
						fmt.Printf("\t%.4f", ratio(x, n)/1000)
					}
					b := forwardBytes(index)
					fmt.Printf("\t%.4f\t%.6f\t%d\t%.6f\n", ratio(v[9], n), tick*ratio(v[4], g.steps()), b, ratio(b*n, v[2])/1000)
				}
				for j, slot := range widthSlot {
					v := widthJobs(g.s, w, slot, n)
					emit(j, widthName[j], v)
					for i, x := range v {
						total[i] += x
					}
				}
				emit(len(widthSlot), "all", total)
			}
		}
	}
}
