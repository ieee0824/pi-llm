//go:build ignore

package main

import "fmt"

// Apply the prespecified H3e and H3d thresholds to integer microseconds,
// before rounding the percentage or normalizing by the same token count.
type pickTime struct {
	first, work int
	pass        [2]int
}

func (p pickTime) total() int { return p.pass[0] + p.pass[1] }

func choice(times []pickTime, transfer bool) (int, []bool) {
	check(len(times) > 1, "need a control and a candidate")
	base := times[0]
	eligible := make([]bool, len(times))
	best := 0
	for j, t := range times {
		if j == 0 {
			continue
		}
		if transfer {
			// H3e: two faster passes, >0.20%, first at most +5%,
			// strictly less time in FFN, O, attention and miscellaneous.
			eligible[j] = t.pass[0] < base.pass[0] && t.pass[1] < base.pass[1] &&
				500*(base.total()-t.total()) > base.total() && t.work < base.work && 20*t.first <= 21*base.first
		} else {
			// H3d: plain is a build control, never a selectable variant.
			eligible[j] = j > 1 && passesCutoff(base.pass[0], base.pass[1], t.pass[0], t.pass[1], base.first, t.first)
		}
		if eligible[j] && t.total() < times[best].total() {
			best = j
		}
	}
	// Priority order is encoded by the caller. Compare to the global
	// minimum to avoid chaining multiple 0.10-point tolerances.
	for j, t := range times {
		if eligible[j] && 1000*(t.total()-times[best].total()) <= base.total() {
			return j, eligible
		}
	}
	return 0, eligible
}

func pickReport(rows []sample) {
	transfer := len(selectRows(rows, "passo2", "", 0, 0)) != 0
	names := []string{"passo2", "passadd2", "turnadd2"}
	if !transfer {
		names = []string{"old", "plain", "overfeed", "staged3"}
		for _, v := range []string{"joinpass", "joinadd", "jointurn"} {
			if len(selectRows(rows, v, "", 0, 0)) != 0 {
				names = append(names, v)
			}
		}
		check(len(names) == 5, "expected exactly one joined candidate")
	}
	check(len(rows) == 8*len(names), "incomplete comparison")
	times := make([]pickTime, len(names))
	for j, v := range names {
		t := &times[j]
		for pass := 1; pass <= 2; pass++ {
			set := selectRows(rows, v, "D", pass, 0)
			seen := [5]bool{}
			for _, s := range set {
				check(s.stage == "dev" && s.q >= 1 && s.q <= 4 && !seen[s.q], "unexpected or duplicate dev prompt")
				seen[s.q] = true
			}
			g := summarize(set)
			check(g.answers == 4 && g.steps() == 839 && g.s["proposed"] == 320 && g.s["verified"] == 223, "D route changed: %s", v)
			t.pass[pass-1] = g.s["decode_us"]
			t.first += g.s["first_us"]
			for _, key := range []string{"d_ff", "d_down", "d_out", "d_attn", "d_misc"} {
				check(g.s[key] > 0, "missing %s in %s", key, v)
				t.work += g.s[key]
			}
		}
	}
	winner, eligible := choice(times, transfer)
	fmt.Println("variant\tpass1_us\tpass2_us\tdecode_us\tfirst_us\twork_us\tsave_pct\teligible\tselected")
	for i, t := range times {
		fmt.Printf("%s\t%d\t%d\t%d\t%d\t%d\t%.6f\t%t\t%t\n", names[i], t.pass[0], t.pass[1], t.total(), t.first, t.work,
			100*ratio(times[0].total()-t.total(), times[0].total()), eligible[i], i == winner)
	}
}
