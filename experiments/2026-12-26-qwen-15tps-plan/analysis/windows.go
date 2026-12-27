//go:build ignore

package main

import "fmt"

type window struct{ first, last, steps, pairs, us int }

func (w *window) add(lo, hi, us int) {
	if w.first == 0 {
		w.first = lo
	}
	w.last = hi
	w.steps += hi - lo + 1
	w.pairs += hi - lo
	w.us += us
}

// Grouped form assigns both tokens to the bin containing the first of
// the two. The literal form reports the time at each hard boundary.
func timeBins(r sample, grouped bool) [4]window {
	var bins [4]window
	visitIntervals(r, grouped, func(lo, hi, k, us int) {
		bins[k].add(lo, hi, us)
	})
	return bins
}

// Positions are one-based. The first generated ID belongs to the prompt
// timing, so the first interval always starts at the second ID.
func visitIntervals(r sample, grouped bool, visit func(lo, hi, k, us int)) {
	a := r.elapsed
	check(len(a) >= 2 && len(a) <= 512, "wrong length")
	pairs := 0
	total := 0
	for i := 1; i < len(a); {
		j := i
		if grouped {
			check(a[i]-a[i-1] >= 1000, "unpaired interval %s/%d", r.id(), i)
			if j+1 < len(a) && a[j+1]-a[j] < 1000 {
				check(a[j+1] > a[j], "nonpositive burst")
				j++
				pairs++
			}
		}
		k := 0
		for i+1 > 64<<k {
			k++
		}
		d := a[j] - a[i-1]
		check(d > 0, "nonpositive delta")
		visit(i+1, j+1, k, d)
		total += d
		i = j + 1
	}
	check(total == r.s["decode_us"] && (!grouped || pairs == r.s["verified"]), "cadence mismatch %s", r.id())
}
func windows(rows []sample) {
	_ = challenge(rows)
	check(len(rows) == 8, "need 2 long questions, 2 images and 2 passes")
	fmt.Println("variant\topt\tpass\tq\tlength\teos\tmode\trange\tfrom\tthrough\tsteps\tpairs\tdecode_us\ttok_s")
	for _, r := range rows {
		check(r.stage == "long" && r.opt == "D" && (r.q == 4 || r.q == 8) && r.pass <= 2, "wrong long condition")
		for _, kind := range []string{"exact", "grouped"} {
			for k, w := range timeBins(r, kind == "grouped") {
				fmt.Printf("%s\t%s\t%d\t%d\t%d\t%d\t%s\t%s", r.variant, r.opt, r.pass, r.q, len(r.elapsed), r.s["eos"], kind, []string{"1-64", "65-128", "129-256", "257-512"}[k])
				if w.steps == 0 {
					fmt.Print("\tNA\tNA\t0\tNA\t0\tNA\n")
					continue
				}
				pairs := "NA"
				if kind == "grouped" {
					pairs = fmt.Sprint(w.pairs)
				}
				fmt.Printf("\t%d\t%d\t%d\t%s\t%d\t%.6f\n", w.first, w.last, w.steps, pairs, w.us, speed(w.steps, w.us))
			}
		}
	}
}
