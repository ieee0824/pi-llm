//go:build ignore

// The Roofline sensitivity calculation is a counterfactual for mix5.
// It is not a bandwidth measurement or a simulated benchmark.
package main

import (
	"fmt"
	"math"
)

var sections = []string{"misc", "qkv", "attn", "out", "ff", "down", "head", "top"}

func verifyBudget(a answer, where string) {
	for j, section := range sections {
		t := 0
		for k, field := range costs {
			key := fmt.Sprintf("w%d%d", k, j)
			us, ok := a.s[key]
			check(ok && us >= 0 && (us == 0 || a.s[field] > 0), "invalid cost %s %s", key, where)
			t += us
		}
		v, ok := a.s["d_"+section]
		check(ok && v == t, "invalid section sum %s %d vs %d %s", section, t, v, where)
	}
}

// 24 layers. Each 32 weights require 16 bytes of codes and a 4-byte scale.
// In the combined gate/up tail, two sets of 256 rows run in the same job.
var traffic = [5]int{2 * 256 * 896, 4608 * 896, 4608 * 896, 128 * 4864, 768 * 4864}

// Longest lane path from edge.tsv (old1 + new2), span.tsv,
// and condense-replay.log, all checked against the old FP32 outputs.
var issues = [2][5]int{{7077, 35298, 35298, 12682, 36214}, {9936, 58881, 58881, 17844, 54926}}

func floorMS(width, panel int, bandwidth, fraction float64) float64 {
	memory := float64(traffic[panel]*24*5/8) / 1e6 / bandwidth
	// A 16-wide instruction occupies four cycles on the 300 MHz QPU.
	arithmetic := float64(issues[width][panel]*24*4) / 300000 * fraction
	return math.Max(memory, arithmetic)
}

func budgetSplit(g, base statsGroup, c string) {
	n := g.s["proposed"]
	h := g.s["verified"]
	freq := [3]int{g.steps() - n - h, n - h, h}
	for k, key := range costs {
		jobs := freq[k]
		check(jobs > 0, "missing category %v", key)
		sum := 0
		fmt.Printf("%s\t%s\t%d\t%.5f", c, key[:len(key)-3], jobs, .001*ratio(g.s[key], jobs))
		for j := range sections {
			t := g.s[fmt.Sprintf("w%d%d", k, j)]
			sum += t
			fmt.Printf("\t%.5f", .001*ratio(t, jobs))
		}
		// Section timers run between marks, so a particular kind may
		// receive small costs from the previous kind. Preserve the sign.
		fmt.Printf("\t%.5f\t%.5f\n", .001*ratio(g.s[key]-sum, jobs), 100*(g.ms()/base.ms()-1))
	}
}

// Required saved forwards as fraction of continuation positions. A success
// costs P instead of two singletons. Each rejection costs M instead of S.
// For b misses per hit, r is feasible only if r*(2+b)<=1.
func requiredRate(S, M, P, b float64) (r, cap float64) {
	cap = 1 / (2 + b)
	if S <= 1000.0/15 {
		return 0, cap
	}
	gain := 2*S - P + b*(S-M)
	if gain <= 0 {
		return math.Inf(1), cap
	}
	return (S - 1000.0/15) / gain, cap
}

// The two measured components are parallel,wait. parallel may already
// be longer than the estimated GPU interval. Keep it in the overlap case.
// Do not silently turn excess estimated cost into an alleged speedup.
func residualMS(pre, parallel, collect, lower float64, stage string) float64 {
	switch stage {
	case "main":
		return pre + math.Max(parallel, lower) + collect
	case "all":
		return lower
	default:
		panic("wrong stage")
	}
}

func budgetCeiling(rows []sample, g statsGroup, c string) {
	n, h := g.s["proposed"], g.s["verified"]
	freq := [3]int{g.steps() - n - h, n - h, h}
	eligible := 0
	for _, s := range rows {
		eligible += (len(s.rows) - 1) / 2
	}
	single, pair := freq[0], n
	check(single > 0 && pair > 0 && h > 0, "empty budget")
	for _, b := range []float64{3, 3.2, 3.4, 3.6, 4, math.Inf(1)} {
		for _, scale := range []float64{1, .9, 0} {
			for _, path := range []string{"main", "all"} {
				var estimated [2]float64
				var exceed int
				for w, jobs := range []int{single, pair} {
					for j := range 5 {
						val := func(t int) float64 { return .001 * ratio(g.s[fmt.Sprintf("f%d%d%d", w, j, t)], jobs) }
						lower := floorMS(w, j, b, scale)
						if lower > val(2)+val(3) {
							exceed++
						}
						estimated[w] += residualMS(val(1), val(2), val(4), lower, path)
					}
				}
				var prices [3]float64
				ms := 0.
				for kind, key := range costs {
					w := min(kind, 1)
					ff := g.s[fmt.Sprintf("w%d4", kind)] + g.s[fmt.Sprintf("w%d5", kind)]
					// Replace each kind's FFN by a common value at the
					// corresponding width. No change to non-FFN time.
					outside := .001 * ratio(g.s[key]-ff, freq[kind])
					newoff := estimated[w]
					if path == "main" {
						// Keep the measured FFN overhead outside the five kernels.
						// Match the used accounting even if timer boundaries differ.
						var measured int
						for j := range 5 {
							for t := 1; t < 5; t++ {
								measured += g.s[fmt.Sprintf("f%d%d%d", w, j, t)]
							}
						}
						outside = .001 * (ratio(g.s[key], freq[kind]) - ratio(measured, []int{single, pair}[w]))
					}
					prices[kind] = outside + newoff
					ms += prices[kind] * float64(freq[kind])
				}
				S, M, P := prices[0], prices[1], prices[2]
				perfect := float64(g.steps()-2*eligible)*S + float64(eligible)*P
				need, cap := requiredRate(S, M, P, ratio(n-h, h))
				ideal, _ := requiredRate(S, M, P, 0)
				fmt.Printf("%s\t%g\t%.2f\t%s\t%d\t%.5f\t%.5f\t%.5f\t%.5f\t%.5f\t%.5f\t%.5f\t%+.5f\t%.5f\t%.5f\t%.5f\t%.5f\n",
					c, b, scale, path, exceed, estimated[0], estimated[1], S, M, P, ms/float64(g.steps()), 1000*float64(g.steps())/ms,
					ms/float64(g.steps())-1000.0/15, 100*need, 100*cap, 100*ideal, 1000*float64(g.steps())/perfect)
			}
		}
	}
}

func budgetReport(rows []sample, mode string) {
	if mode == "split" {
		fmt.Println("opt\tkind\tcalls\tms_call\tmisc\tqkv\tattn\tout\tff\tdown\thead\ttop\toutside\tprobe_overhead_pct")
	} else {
		fmt.Println("opt\tGB_s\tissue_fraction\tscope\texceed_jobs\tff_1\tff_2\tS_ms\tM_ms\tP_ms\tms_step\tmodeled_tok_s\tgap_ms\tr_needed_pct\tr_cap_pct\tr_no_miss_pct\tperfect_tok_s")
	}
	for _, c := range []string{"A", "D"} {
		chosen := selectRows(rows, "mixprobe", c, 0, 0)
		g := summarize(chosen)
		base := summarize(selectRows(rows, "mix5", c, 0, 0))
		check(g.answers == 8 && base.answers == 8 && g.steps() == base.steps(), "incomplete diagnostic %s", c)
		for _, key := range []string{"proposed", "verified"} {
			check(g.s[key] == base.s[key], "different routing %s", key)
		}
		if mode == "split" {
			budgetSplit(g, base, c)
		} else {
			budgetCeiling(chosen, g, c)
		}
	}
}
