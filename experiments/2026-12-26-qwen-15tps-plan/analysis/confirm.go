//go:build ignore

package main

import (
	"fmt"
	"math"
	"math/rand"
	"slices"
	"strings"
)

// Verify the sequence as well as the balance. The caller supplies directories
// in measurement order. load() already validated the rotation within a block,
// clocks, CRCs and bit-level agreement of every trace.
func challenge(rows []sample) string {
	names := groupNames(rows)
	check(len(names) == 2 && slices.Contains(names, "old"), "expected a single challenger and old")
	for _, v := range names {
		if v != "old" {
			return v
		}
	}
	panic("missing challenger")
}

func checkTrial(rows []sample) string {
	v := challenge(rows)
	const n = 12
	check(len(rows) == 16*n, "need 4 passes of 4 conditions × 12 answers")
	for i, d := range "1243231434214132" {
		b := rows[i*n : (i+1)*n]
		name, c := "old", "A"
		if d > '2' {
			name = v
		}
		if d == '2' || d == '4' {
			c = "D"
		}
		for j, r := range b {
			check(r.block == b[0].block && r.stage == "final" && r.opt == c && r.variant == name && r.pass == i/4+1 && r.q == (j+3*(i/4))%n+1, "trial order block %d question %d", i+1, j+1)
		}
	}
	return v
}

func medianUs(a []int) float64 {
	check(len(a) > 0 && slices.IsSorted(a), "median expects sorted, nonempty data")
	return float64(a[(len(a)-1)/2]+a[len(a)/2]) / 2e6
}
func reaches(g statsGroup) bool { return g.steps() > 0 && g.steps()*1000000 >= 15*g.s["decode_us"] }
func subset(rows []sample, keep func(int) bool) []sample {
	var out []sample
	for _, r := range rows {
		if keep(r.q) {
			out = append(out, r)
		}
	}
	return out
}
func questionRange(q int) string {
	if q <= 3 {
		return "C"
	}
	if q <= 6 {
		return "Go"
	}
	if q <= 9 {
		return "programming"
	}
	return "computer"
}
func reportTrial(rows []sample, byQuestion bool) {
	v := checkTrial(rows)
	fmt.Println("opt\tgroup\tqueries\told_steps\told_tok_s\tnew_tok_s\tdiff_tok_s\ttime_save_pct\tnew_min_tok_s\tnew_max_tok_s\told_first_s\tnew_first_s\told_median_first_s\tnew_median_first_s\tfirst_delta_pct\told_overall_tok_s\tnew_overall_tok_s\told_host_tok_s\tnew_host_tok_s\told_host_s\tnew_host_s\tpasses_ge15\tnew_ge15\tfirst_ok")
	for _, c := range []string{"A", "D"} {
		x := selectRows(rows, "", c, 0, 0)
		printGroup := func(key string, a []sample) {
			before := summarize(selectRows(a, "old", "", 0, 0))
			after := summarize(selectRows(a, v, "", 0, 0))
			check(before.steps() == after.steps() && before.answers == after.answers && before.answers%4 == 0, "unpaired group")
			passes := 0
			for k := 1; k <= 4; k++ {
				if reaches(summarize(selectRows(a, v, "", k, 0))) {
					passes++
				}
			}
			first := 100 * (after.meanFirst()/before.meanFirst() - 1)
			fmt.Printf("%s\t%s\t%d\t%d\t%.6f\t%.6f\t%.6f\t%.5f\t%.6f\t%.6f\t%.5f\t%.5f\t%.5f\t%.5f\t%.4f", c, key, before.answers/4, before.steps(), before.rate(), after.rate(), after.rate()-before.rate(), 100*(1-after.ms()/before.ms()), after.min, after.max, before.meanFirst(), after.meanFirst(), medianUs(before.first), medianUs(after.first), first)
			for _, key := range []string{"total_us", "wall_us"} {
				for _, g := range []statsGroup{before, after} {
					fmt.Printf("\t%.6f", speed(g.s["tokens"], g.s[key]))
				}
			}
			fmt.Printf("\t%.5f\t%.5f\t%d\t%t\t%t\n", float64(before.s["wall_us"])/1e6, float64(after.s["wall_us"])/1e6, passes, reaches(after), 100*after.s["first_us"] <= 105*before.s["first_us"])
		}
		if byQuestion {
			for i := 1; i <= 12; i++ {
				printGroup(fmt.Sprintf("q%02d", i), subset(x, func(q int) bool { return q == i }))
				printGroup(fmt.Sprintf("except%02d", i), selectRows(x, "", "", 0, i))
			}
		} else {
			printGroup("all", x)
			printGroup("code", subset(x, func(q int) bool { return q <= 6 }))
			printGroup("explanation", subset(x, func(q int) bool { return q > 6 }))
			for _, k := range strings.Fields("C Go programming computer") {
				printGroup(k, subset(x, func(q int) bool { return questionRange(q) == k }))
			}
		}
	}
}

type paired struct{ n, before, after int }

func (p *paired) add(g paired) { p.n += g.n; p.before += g.before; p.after += g.after }
func (p paired) metrics() [3]float64 {
	a, b := speed(p.n, p.before), speed(p.n, p.after)
	// Subtract integer times first. A fused multiply-subtract of two rates
	// may leave a tiny residue even when the times are identical.
	delta := a * ratio(p.before-p.after, p.after)
	return [3]float64{a, b, delta}
}
func percentile(sorted []float64, prob float64) float64 {
	x := prob * float64(len(sorted)-1)
	k := int(x)
	return sorted[k] + (sorted[int(math.Ceil(x))]-sorted[k])*(x-float64(k))
}

// Every draw selects a question with its four paired measurements. The
// two strata and the same draws are used for A and D. No resampling runs.
func bootstrap(a [12]paired) [3][3]float64 {
	const reps = 10000
	rnd := rand.New(rand.NewSource(20261226))
	var sums paired
	for _, p := range a {
		sums.add(p)
	}
	var draws [3][]float64
	for range reps {
		var s paired
		for _, start := range []int{0, 6} {
			for range 6 {
				s.add(a[start+rnd.Intn(6)])
			}
		}
		for k, z := range s.metrics() {
			draws[k] = append(draws[k], z)
		}
	}
	var out [3][3]float64
	for k, z := range sums.metrics() {
		slices.Sort(draws[k])
		out[k] = [3]float64{z, percentile(draws[k], .025), percentile(draws[k], .975)}
	}
	return out
}
func intervalReport(rows []sample) {
	v := checkTrial(rows)
	fmt.Println("opt\tmeasure\ttok_s\tlo95\thi95")
	for _, c := range []string{"A", "D"} {
		var a [12]paired
		for i := range a {
			x := subset(rows, func(q int) bool { return q == i+1 })
			before := summarize(selectRows(x, "old", c, 0, 0))
			after := summarize(selectRows(x, v, c, 0, 0))
			check(before.steps() == after.steps() && before.answers == 4 && after.answers == 4, "incomplete pair")
			a[i] = paired{before.steps(), before.s["decode_us"], after.s["decode_us"]}
		}
		for i, r := range bootstrap(a) {
			fmt.Printf("%s\t%s\t%.6f\t%.6f\t%.6f\n", c, []string{"old", v, "difference"}[i], r[0], r[1], r[2])
		}
	}
}

func rep16(ids []int) (int, int) {
	n := max(0, len(ids)-15)
	seen := map[[16]int]bool{}
	for i := range n {
		seen[[16]int(ids[i:i+16])] = true
	}
	return n - len(seen), n
}

type repeated struct{ texts, eos, tokens, four, n4, sixteen, n16, loops, longest int }

func (g *repeated) add(ids []int, eos int) {
	a, b := rep4(ids)
	d, e := rep16(ids)
	_, span := loop(ids)
	g.texts++
	g.eos += eos
	g.tokens += len(ids)
	g.four += a
	g.n4 += b
	g.sixteen += d
	g.n16 += e
	if span > 0 {
		g.loops++
	}
	g.longest = max(g.longest, span)
}
func repetitions(rows []sample) {
	checkTrial(rows)
	fmt.Println("opt\tlength\tqueries\tsource_eos\ttext_tokens\tdup4\twindows4\trep4_pct\tdup16\twindows16\trep16_pct\tloops\tlongest_loop")
	for _, c := range []string{"A", "D"} {
		var full, common repeated
		for i := 1; i <= 12; i++ {
			x := subset(rows, func(q int) bool { return q == i })
			a := selectRows(x, "old", c, 1, 0)[0]
			n := min(len(selectRows(x, "old", "A", 1, 0)[0].ids), len(selectRows(x, "old", "D", 1, 0)[0].ids))
			full.add(a.ids, a.s["eos"])
			common.add(a.ids[:n], a.s["eos"])
		}
		for i, g := range []repeated{full, common} {
			fmt.Printf("%s\t%s\t%d\t%d\t%d\t%d\t%d\t%.4f\t%d\t%d\t%.4f\t%d\t%d\n", c, []string{"full", "common"}[i], g.texts, g.eos, g.tokens, g.four, g.n4, 100*ratio(g.four, g.n4), g.sixteen, g.n16, 100*ratio(g.sixteen, g.n16), g.loops, g.longest)
		}
	}
}

// Exploratory, added after the first pass. The trace comparison in load()
// ensures the answer is identical. Count its repeated windows just once.
func detailCounts(rows []sample) (rep repeated, passes int) {
	check(len(rows) == 4, "need all four new answers")
	a := rows[0]
	rep.add(a.ids, a.s["eos"])
	for _, r := range rows {
		for _, key := range []string{"tokens", "eos", "proposed", "verified"} {
			check(r.s[key] == a.s[key], "inconsistent %s for %s", key, a.id())
		}
		if reaches(summarize([]sample{r})) {
			passes++
		}
	}
	return
}

func questionDetails(rows []sample) {
	v := checkTrial(rows)
	fmt.Println("opt\tq\tgroup\ttext_tokens\teos\tproposals\thits\tdup4\twindows4\trep4_pct\tdup16\twindows16\trep16_pct\tloop_span\told_tok_s\tnew_tok_s\tpasses_ge15")
	for _, opt := range []string{"A", "D"} {
		for q := 1; q <= 12; q++ {
			pair := subset(rows, func(i int) bool { return q == i })
			old := summarize(selectRows(pair, "old", opt, 0, 0))
			after := selectRows(pair, v, opt, 0, 0)
			rep, passes := detailCounts(after)
			a := after[0].s
			fmt.Printf("%s\t%d\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%.4f\t%d\t%d\t%.4f\t%d\t%.6f\t%.6f\t%d\n",
				opt, q, questionRange(q), rep.tokens, rep.eos, a["proposed"], a["verified"], rep.four, rep.n4, 100*ratio(rep.four, rep.n4),
				rep.sixteen, rep.n16, 100*ratio(rep.sixteen, rep.n16), rep.longest, old.rate(), summarize(after).rate(), passes)
		}
	}
}
