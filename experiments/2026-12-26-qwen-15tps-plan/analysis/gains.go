//go:build ignore

package main

import (
	"fmt"
	"math"
)

var decodeParts = []string{"d_ff", "d_down", "d_qkv", "d_out", "d_attn", "d_head", "d_misc", "d_top"}

// Separate two different, complete accounts of the same observed saving.
// Positive numbers always denote milliseconds saved per continuation ID.
type saving struct {
	price, count, total float64
	parts               [9]float64
}

func splitSaving(a, b statsGroup) saving {
	n := a.steps()
	check(n > 0 && b.steps() == n && a.answers == b.answers, "different token counts in comparison")
	for _, g := range []statsGroup{a, b} {
		check(g.s["decode_us"] > 0 && g.calls() > 0 && g.calls() <= n && g.calls()*2 >= n, "invalid number of one- or two-ID calls")
	}
	f0, f1 := ratio(a.calls(), n), ratio(b.calls(), n)
	z := saving{price: (a.cost() - b.cost()) * (f0 + f1) * .5, count: (f0 - f1) * (a.cost() + b.cost()) * .5, total: a.ms() - b.ms()}
	check(math.Abs(z.price+z.count-z.total) < 1e-8, "inconsistent call decomposition")
	u, v := a.s["decode_us"], b.s["decode_us"]
	sum := 0.
	for i, k := range decodeParts {
		x, ok1 := a.s[k]
		y, ok2 := b.s[k]
		check(ok1 && ok2 && x >= 0 && y >= 0, "invalid section %s", k)
		u -= x
		v -= y
		z.parts[i] = .001 * ratio(x-y, n)
		sum += z.parts[i]
	}
	check(u >= 0 && v >= 0, "overlapping phase timers")
	z.parts[8] = .001 * ratio(u-v, n)
	check(math.Abs(z.total-sum-z.parts[8]) < 1e-8, "inconsistent phase decomposition")
	return z
}
func gainsReport(rows []sample) {
	v := checkTrial(rows)
	fmt.Print("opt\tgroup\tsteps\told_calls\tnew_calls\told_cost_ms\tnew_cost_ms\told_skip_pct\tnew_skip_pct\told_ms\tnew_ms\tsaved_ms\tcost_effect_ms\tcount_effect_ms")
	for _, k := range decodeParts {
		fmt.Printf("\tsaved_%s_ms", k[2:])
	}
	fmt.Println("\tsaved_untracked_ms\tremaining_ms\tneeded_cost_ms_at_current_skip\tneeded_skip_pct_at_current_cost")
	for _, opt := range []string{"A", "D"} {
		all := selectRows(rows, "", opt, 0, 0)
		for _, name := range []string{"all", "code", "explanation"} {
			selected := subset(all, func(q int) bool { return name == "all" || (q <= 6) == (name == "code") })
			for _, r := range selected {
				for _, k := range decodeParts {
					_, ok := r.s[k]
					check(ok, "missing phase %s in %s", k, r.block)
				}
			}
			a, b := summarize(selectRows(selected, "old", "", 0, 0)), summarize(selectRows(selected, v, "", 0, 0))
			z := splitSaving(a, b)
			const target = 1000. / 15
			n := b.steps()
			fmt.Printf("%s\t%s\t%d\t%d\t%d\t%.6f\t%.6f\t%.6f\t%.6f\t%.6f\t%.6f\t%.6f\t%.6f\t%.6f", opt, name, n, a.calls(), b.calls(), a.cost(), b.cost(), 100*ratio(a.s["verified"], n), 100*ratio(b.s["verified"], n), a.ms(), b.ms(), z.total, z.price, z.count)
			for _, ms := range z.parts {
				fmt.Printf("\t%.6f", ms)
			}
			fmt.Printf("\t%.6f\t%.6f\t%.6f\n", b.ms()-target, target*ratio(n, b.calls()), 100*(1-target/b.cost()))
		}
	}
}
