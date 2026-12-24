package main

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// These are descriptive statistics for a single boot. The unit of
// observation is one request, not one token of its continuation.
func relativeSpread(times []float64) (mid, madPct, spanPct float64) {
	check(len(times) > 1 && slices.Min(times) > 0, "need repeated positive times")
	mid = median(times)
	deviations := make([]float64, len(times))
	for i, x := range times {
		deviations[i] = math.Abs(x - mid)
	}
	return mid, median(deviations) / mid * 100, (slices.Max(times) - slices.Min(times)) / mid * 100
}

func describeTimes(task, platform, version string, times []float64) {
	mid, mad, span := relativeSpread(times)
	fmt.Printf("%s %s %s %d %.4f %.4f %.4f %.5f %.5f\n",
		task, platform, version, len(times), slices.Min(times), mid, slices.Max(times), mad, span)
}

func stability(qemu, pi string, full bool) {
	const header = "task engine version reps min_ms median_ms max_ms mad_pct span_pct"
	if !full {
		checkPlatforms(qemu, pi)
		fmt.Println(header)
		for i, path := range []string{qemu, pi} {
			r := readLayer(path)
			check(len(r.groups) == 14, "need one standard untimed sweep for each engine")
			for _, g := range r.groups {
				if g.kind != "KVFAST" || g.end != 2047 {
					continue
				}
				x, y, _ := compareCases(g, 0, 1, "us")
				for j, v := range [][]float64{x, y} {
					describeTimes(fmt.Sprintf("layer_n%d", g.n), []string{"QEMU", "Pi"}[i], []string{"old", "fast"}[j], v)
				}
			}
		}
		return
	}

	f, a := paired(qemu, false)
	y, b := paired(pi, false)
	check(f == y && !a[0].a.board && b[0].a.board && a[0].a.inputIds == b[0].a.inputIds, "different builds, inputs or wrong platform")
	// All repeats on one engine were already checked against its prime.
	left, right := a[0].a.steps, b[0].a.steps
	check(len(left) == len(right), "unequal continuation lengths")
	matched := 0
	for i, step := range left {
		if strings.Fields(step.prediction)[0] == strings.Fields(right[i].prediction)[0] {
			matched++
		}
	}
	fmt.Printf("Same input. Matched greedy token IDs at %d/%d positions across engines. Scores are compared within an engine only.\n", matched, len(left))
	fmt.Println(header)
	for i, group := range [][]pair{a, b} {
		for j, variant := range []string{"old", "fast"} {
			var times, wall, cpu []float64
			for _, p := range group {
				q := p.a
				if j == 1 {
					q = p.b
				}
				s, _ := duration(q)
				times = append(times, 1000*s/float64(len(q.steps)-1))
				if !q.board && q.cpuS > 0 {
					wall = append(wall, 1000*q.wallS)
					cpu = append(cpu, 1000*q.cpuS)
				}
			}
			describeTimes("continuation_ms_per_token", []string{"QEMU_F", "Pi_Y"}[i], variant, times)
			if len(cpu) != 0 {
				// ps belongs to the entire request, not just its continuation.
				describeTimes("request_wall_ms", "QEMU_F", variant, wall)
				describeTimes("request_cpu_ms", "QEMU_F", variant, cpu)
			}
		}
	}
}
