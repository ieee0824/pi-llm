//go:build ignore

package main

import "fmt"

// One returning ID does not tell us whether there was a rejected draft.
// Only a verified pair can be identified by the return cadence.
type cadenceBin struct {
	one, pair, oneUS, pairUS int
	shortMax, longMin        int
}

func (b *cadenceBin) observe(lo, hi, us int, a []int) {
	b.longMin = minNonzero(b.longMin, a[lo-1]-a[lo-2])
	if lo == hi {
		b.one++
		b.oneUS += us
	} else {
		b.pair++
		b.pairUS += us
		b.shortMax = max(b.shortMax, a[hi-1]-a[hi-2])
	}
}

func minNonzero(a, b int) int {
	if a == 0 {
		return b
	}
	return min(a, b)
}

func (b cadenceBin) steps() int     { return b.one + 2*b.pair }
func (b cadenceBin) elapsedUS() int { return b.oneUS + b.pairUS }

type extraPair struct{ bucket, us int }
type cadenceStudy struct {
	bins  [5]cadenceBin // 2–64, 65–128, 129–256, 257–512, all
	extra []extraPair
}

func (d *cadenceStudy) add(r sample) {
	// Never pair across an answer boundary or around an existing hit.
	run := -1
	previous := 0
	visitIntervals(r, true, func(lo, hi, k, us int) {
		check(r.elapsed[lo-1]-r.elapsed[lo-2] >= 10000, "1ms and 10ms thresholds disagree %s at %d", r.id(), lo)
		d.bins[k].observe(lo, hi, us, r.elapsed)
		d.bins[4].observe(lo, hi, us, r.elapsed)
		if hi != lo {
			run = -1
		} else if run == -1 {
			run, previous = k, us
		} else {
			d.extra = append(d.extra, extraPair{run, previous + us})
			run = -1
		}
	})
}

// Sensitivity calculation only. Reuse the observed time of an actual
// successful pair in its starting bin. There is no model for whether
// the two remaining positions can be predicted in the first place.
func (d cadenceStudy) whatIf() (int, float64) {
	total := float64(d.bins[4].elapsedUS())
	n := 0
	for _, extra := range d.extra {
		b := d.bins[extra.bucket]
		if b.pair > 0 {
			total += ratio(b.pairUS, b.pair) - float64(extra.us)
			n++
		}
	}
	return n, total
}

func cadence(rows []sample) {
	if rows[0].stage == "final" {
		checkTrial(rows)
	}
	fmt.Println("variant\topt\tstart\tsteps\tone\tpairs\tone_us\tpair_us\ttok_s\tone_ms\tpair_ms\tpair_tok_s\tpair_ge15\tmax_second_us\tmin_compute_us\tadjacent\timputed_pairs\timputed_tok_s")
	for _, name := range groupNames(rows) {
		for _, opt := range []string{"A", "D"} {
			batch := selectRows(rows, name, opt, 0, 0)
			if len(batch) == 0 {
				continue
			}
			var d cadenceStudy
			for _, r := range batch {
				d.add(r)
			}
			all := summarize(batch)
			v := d.bins[4]
			check(v.steps() == all.steps() && v.pair == all.s["verified"] && v.elapsedUS() == all.s["decode_us"], "cadence accounting %s %s", name, opt)
			for _, i := range []int{4, 0, 1, 2, 3} {
				b := d.bins[i]
				if b.steps() == 0 {
					continue
				}
				tag := [...]string{"2-64", "65-128", "129-256", "257-512", "all"}[i]
				fmt.Printf("%s\t%s\t%s\t%d\t%d\t%d\t%d\t%d\t%.6f", name, opt, tag, b.steps(), b.one, b.pair, b.oneUS, b.pairUS, speed(b.steps(), b.elapsedUS()))
				if b.one > 0 {
					fmt.Printf("\t%.5f", .001*ratio(b.oneUS, b.one))
				} else {
					fmt.Print("\tNA")
				}
				if b.pair > 0 {
					fmt.Printf("\t%.5f\t%.6f\t%t\t%d", .001*ratio(b.pairUS, b.pair), speed(2*b.pair, b.pairUS), 2_000_000*b.pair >= 15*b.pairUS, b.shortMax)
				} else {
					fmt.Print("\tNA\tNA\tNA\tNA")
				}
				fmt.Printf("\t%d", b.longMin)
				if i == 4 {
					n, t := d.whatIf()
					fmt.Printf("\t%d\t%d\t%.6f\n", len(d.extra), n, 1e6*float64(b.steps())/t)
				} else {
					fmt.Println("\tNA\tNA\tNA")
				}
			}
		}
	}
}
