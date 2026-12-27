//go:build ignore

package main

import (
	"fmt"
	"math"
	"slices"
)

var costs = []string{"one_us", "miss_us", "pair_us"}

// Compare the adopted preset with an otherwise identical image which uses
// the existing token timestamps. The FFN panel timers must stay switched off.
func checkMeter(rows []sample) {
	group := groupNames(rows)
	check(len(group) == 2 && slices.Contains(group, "meter"), "expected one comparison for meter")
	type key struct {
		name, opt string
		pass, q   int
	}
	seen := map[key]bool{}
	routes := map[string][2]int{}
	for _, r := range rows {
		k := key{r.variant, r.opt, r.pass, r.q}
		check(r.stage == "dev" && (r.opt == "A" || r.opt == "D") && r.pass >= 1 && r.pass <= 2 && r.q >= 1 && r.q <= 4 && !seen[k], "unexpected meter question %v", k)
		seen[k] = true
		u := [2]int{r.s["proposed"], r.s["verified"]}
		prev, ok := routes[r.id()]
		check(!ok || prev == u, "different draft counts %v", k)
		routes[r.id()] = u
		_, panels := r.s["f000"]
		_, ranges := r.s["r00n"]
		check(!panels && ranges == (r.variant == "meter"), "wrong meter counters %v", k)
	}
	check(len(seen) == 32, "incomplete metering run")
}

func verifyPrices(a answer, where string) [3]int {
	s := a.s
	n, p, h := len(a.rows)-1, s["proposed"], s["verified"]
	counts := [3]int{n - p - h, p - h, h}
	total := 0
	for k, field := range costs {
		jobs, us := 0, 0
		for i := range 3 {
			key := fmt.Sprintf("r%d%d", i, k)
			num, ok := s[key+"n"]
			t, ok2 := s[key+"t"]
			check(ok && ok2 && num >= 0 && t >= 0 && (num == 0) == (t == 0), "invalid ranges %s %s", where, key)
			jobs += num
			us += t
		}
		check(jobs == counts[k] && us == s[field], "mismatched phases in %s %s: %d vs %d, %d vs %d", where, field, jobs, counts[k], us, s[field])
		total += us
	}
	check(total == s["decode_us"], "pricing gap %s %d", where, s["decode_us"]-total)
	// A pair that starts at continuation 64 or 128 belongs to the
	// earlier bin, including the token completed across the boundary.
	sum := 0
	for i := 0; i < 2; i++ {
		key := fmt.Sprintf("r%d", i)
		sum += s[key+"0n"] + s[key+"1n"] + 2*s[key+"2n"]
		want := min((i+1)*64, n)
		check(sum == want || sum == want+1 && sum <= n && s[key+"2n"] > 0, "wrong price boundary %s %d: %d vs %d", where, i, sum, want)
	}
	return counts
}

func verifyPhases(a answer, where string) {
	counts := verifyPrices(a, where)
	s, p := a.s, a.s["proposed"]
	for i, width := range []int{counts[0], p} {
		for k := range 5 {
			key := fmt.Sprintf("f%d%d", i, k)
			for j := range 5 {
				v, ok := s[key+fmt.Sprint(j)]
				check(ok && v >= 0, "missing or negative %s %d", key, j)
			}
			check(s[key+"0"] == 24*width, "panel count %s %s %d vs %d", where, key, s[key+"0"], 24*width)
		}
	}
}

func phases(rows []sample, mode string) {
	if len(selectRows(rows, "meter", "", 0, 0)) > 0 {
		check(mode == "prices", "no panel timers in a meter run")
		checkMeter(rows)
	}
	if mode == "prices" {
		fmt.Println("opt\trange\tN\tcalls\tsingle\tmiss\tpair\tS_ms\tM_ms\tP_ms\tbreak_even_pct\tall_pairs_tok_s\tgap_us")
	} else {
		fmt.Println("opt\twidth\tpart\tjobs\tprepare_ms_call\tparallel_ms_call\twait_ms_call\tcollect_ms_call\tms_step\tms_call")
	}
	for _, c := range []string{"A", "D"} {
		ordinary := selectRows(rows, "profile", c, 0, 0)
		extra := selectRows(rows, "mixprobe", c, 0, 0)
		meter := selectRows(rows, "meter", c, 0, 0)
		check(len(ordinary) == 0 || len(extra) == 0, "cannot merge two diagnostic images")
		check(len(meter) == 0 || len(ordinary)+len(extra) == 0, "mixed diagnostic prices")
		extra = append(extra, meter...)
		g := summarize(append(ordinary, extra...))
		if g.answers == 0 {
			continue
		}
		s := g.s
		if mode == "prices" {
			for i, label := range []string{"1-64", "65-128", "129+", "all"} {
				var n, t [3]int
				for j := range 3 {
					if i != 3 && j != i {
						continue
					}
					for k := range 3 {
						key := fmt.Sprintf("r%d%d", j, k)
						n[k] += s[key+"n"]
						t[k] += s[key+"t"]
					}
				}
				N := n[0] + n[1] + 2*n[2]
				S, M, P := .001*ratio(t[0], n[0]), .001*ratio(t[1], n[1]), .001*ratio(t[2], n[2])
				gap := 0
				if i == 3 {
					gap = s["decode_us"] - t[0] - t[1] - t[2]
				}
				fmt.Printf("%s\t%s\t%d\t%d\t%d\t%d\t%d\t%.5f\t%.5f\t%.5f\t%.4f\t%.5f\t%d\n", c, label, N, N-n[2], n[0], n[1], n[2], S, M, P, 100*(M-S)/(S+M-P), 2000/P, gap)
			}
			continue
		}
		for i := range 2 {
			for k, label := range []string{"gate_up_tail", "gate", "up", "down_tail", "down"} {
				key := fmt.Sprintf("f%d%d", i, k)
				jobs := s[key+"0"]
				sum := 0
				fmt.Printf("%s\t%d\t%s\t%d", c, i+1, label, jobs)
				for j := 1; j <= 4; j++ {
					v := s[key+fmt.Sprint(j)]
					sum += v
					fmt.Printf("\t%.5f", .001*ratio(v, jobs/24))
				}
				fmt.Printf("\t%.5f\t%.5f\n", .001*ratio(sum, g.steps()), .001*ratio(sum, jobs/24))
			}
		}
	}
}

// Both control passes have the same number of continuation tokens. Express
// the strict 1% and twice-the-spread thresholds as integer comparisons so
// a gain of exactly 1% can never pass because of floating-point rounding.
func passesCutoff(before1, before2, after1, after2, firstBefore, firstAfter int) bool {
	before := before1 + before2
	gain := before - after1 - after2
	spread := max(before1, before2) - min(before1, before2)
	return before1 > after1 && before2 > after2 && 100*gain > before &&
		gain > 4*spread && 100*firstAfter <= 105*firstBefore
}

func decision(rows []sample, ref string) {
	check(ref != "" && len(selectRows(rows, ref, "", 0, 0)) > 0, "missing control %s", ref)
	fmt.Println("opt\tvariant\tpass1_save_pct\tpass2_save_pct\tsave_pct\tcutoff_pct\tfirst_delta_pct\tleave_one_out_save_min\tleave_one_out_save_max\teligible")
	for _, c := range []string{"A", "D"} {
		control := selectRows(rows, ref, c, 0, 0)
		if len(control) == 0 {
			continue
		}
		old1 := summarize(selectRows(control, "", "", 1, 0))
		old2 := summarize(selectRows(control, "", "", 2, 0))
		both := summarize(control)
		check(old1.answers > 0 && old1.answers == old2.answers && old1.steps() == old2.steps() && both.answers == 2*old1.answers, "two control passes required")
		threshold := max(1., 200*math.Abs(old1.ms()-old2.ms())/both.ms())
		for _, v := range groupNames(rows) {
			if v == ref {
				continue
			}
			trial := selectRows(rows, v, c, 0, 0)
			if len(trial) == 0 {
				continue
			}
			check(len(trial) == len(control), "missing trials %s", v)
			var save [3]float64
			for pass := range 3 {
				a, b := summarize(selectRows(control, "", "", pass, 0)), summarize(selectRows(trial, "", "", pass, 0))
				check(a.steps() == b.steps() && a.answers == b.answers, "mismatched trial %s", v)
				save[pass] = 100 * (1 - b.ms()/a.ms())
			}
			var loo []float64
			for _, r := range trial {
				if r.pass != 1 {
					continue
				}
				a, b := summarize(selectRows(control, "", "", 0, r.q)), summarize(selectRows(trial, "", "", 0, r.q))
				loo = append(loo, 100*(1-b.ms()/a.ms()))
			}
			combined := summarize(trial)
			delta := 100 * (combined.meanFirst()/both.meanFirst() - 1)
			p1, p2 := summarize(selectRows(trial, "", "", 1, 0)), summarize(selectRows(trial, "", "", 2, 0))
			ok := passesCutoff(old1.s["decode_us"], old2.s["decode_us"], p1.s["decode_us"], p2.s["decode_us"], both.s["first_us"], combined.s["first_us"])
			fmt.Printf("%s\t%s\t%.5f\t%.5f\t%.5f\t%.5f\t%.5f\t%.5f\t%.5f\t%v\n", c, v, save[1], save[2], save[0], threshold, delta, slices.Min(loo), slices.Max(loo), ok)
		}
	}
}
