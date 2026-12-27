//go:build qwenstudy

package main

import (
	"fmt"
	"math"
	"strings"
)

type look3 struct {
	policy string
	cfg    candidateSetting
	match  int
	high   bool
}

// This searches only the committed IDs, including the prompt. A suffix
// may overlap its earlier occurrence. Its follower must already exist.
func extraID(ids []int, first, minimum int) (int, bool) {
	if minimum == 0 || len(ids) > 4094 || first == 151643 || first == 151645 {
		return 0, false
	}
	length, winner := minimum-1, -1
	for j := len(ids) - 2; j >= 0; j-- {
		if ids[j] != first {
			continue
		}
		n := 1
		for n <= j && n < 12 && ids[j-n] == ids[len(ids)-n] {
			n++
		}
		if n > length {
			length, winner = n, ids[j+1]
			if n == 12 {
				break
			}
		}
	}
	return winner, winner >= 0 && winner != 151643 && winner != 151645
}

type cost3 struct {
	steps, single, miss, pair int
	triple                    [3]int
	regular                   float64
}

func (r *cost3) add(b cost3) {
	r.steps += b.steps
	r.single += b.single
	r.miss += b.miss
	r.pair += b.pair
	r.regular += b.regular
	for i := range b.triple {
		r.triple[i] += b.triple[i]
	}
}
func (r cost3) calls3() int               { return r.triple[0] + r.triple[1] + r.triple[2] }
func (r cost3) elapsed(t float64) float64 { return r.regular + float64(r.calls3())*t }
func (r cost3) check() {
	if r.steps != r.single+r.miss+2*r.pair+r.triple[0]+2*r.triple[1]+3*r.triple[2] {
		panic("overlapping span")
	}
}
func (r cost3) threshold(target float64) string {
	if r.calls3() == 0 {
		return "na"
	}
	// Negative means unattainable even with a zero-duration triple.
	return fmt.Sprintf("%.4f", (target-r.regular)/float64(r.calls3()))
}
func (r cost3) show(opt, name string, omit int, t, base float64) {
	r.check()
	ms := r.elapsed(t)
	fmt.Printf("%s\t%s\t%d\t%.3f\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%.3f\t%.6f\t%.5f\t%s\t%s\n", opt, name, omit, t, r.steps, r.single, r.miss, r.pair, r.triple[0], r.triple[1], r.triple[2], ms, float64(r.steps)*1e3/ms, (1-ms/base)*100, r.threshold(.99*base), r.threshold(float64(r.steps)*1e3/15))
}
func triples(rows []placed, history []int, cp [3]costs, cfg look3) cost3 {
	r := cost3{steps: len(rows)}
	for i := 0; i < len(rows); {
		row := rows[i]
		c := cp[min(i/64, 2)]
		p, ok := chooseProposal(row, cfg.cfg, c)
		if !ok {
			r.regular += c.s
			r.single++
			i++
			continue
		}
		extra, launch := extraID(history[:len(row.prefix)+len(history)-len(rows)-1], p.id, cfg.match)
		// Capacity is the request limit, not the observed end of the answer.
		launch = launch && len(row.prefix)+3 <= 256 && (!cfg.high || p.logit >= float32(math.Log(4)))
		first := i+1 < len(rows) && p.id == row.expect
		if launch {
			n := 1
			if first {
				n++
				if i+2 < len(rows) && extra == rows[i+1].expect {
					n++
				}
			}
			r.triple[n-1]++
			i += n
		} else if first {
			r.regular += c.p
			r.pair++
			i += 2
		} else {
			r.regular += c.m
			r.miss++
			i++
		}
	}
	r.check()
	return r
}

// Noncausal reference. Selecting a miss is dominated by a single (or
// shorter successful pair), except when simulating unusually cheap
// triples. In that case include all outcomes attainable from a proposal.
type span3 struct {
	pair bool
	can  [3]bool
}

func opportunities(rows []placed, history []int, cp [3]costs, scope string) []span3 {
	opt := make([]span3, len(rows))
	for i, r := range rows {
		if !r.legal {
			continue
		}
		if scope == "perfect" {
			opt[i].pair = i+1 < len(rows)
			if i+2 < len(rows) {
				opt[i].can[2] = true
			}
			continue
		}
		proposals := r.options
		if scope == "price" {
			p, ok := chooseProposal(r, candidateSetting{}, cp[min(i/64, 2)])
			if !ok {
				continue
			}
			proposals = []proposal{p}
		}
		for _, p := range proposals {
			first := i+1 < len(rows) && r.expect == p.id
			opt[i].pair = opt[i].pair || first
			prefix := history[:len(r.prefix)+len(history)-len(rows)-1]
			z, ok := extraID(prefix, p.id, 3)
			if !ok || len(r.prefix)+3 > 256 {
				continue
			}
			n := 1
			if first {
				n++
				if i+2 < len(rows) && z == rows[i+1].expect {
					n++
				}
			}
			opt[i].can[n-1] = true
		}
	}
	return opt
}
func best3(spans []span3, cp [3]costs, t float64) cost3 {
	n := len(spans)
	dp := make([]cost3, n+1)
	for i := n - 1; i >= 0; i-- {
		c := cp[min(i/64, 2)]
		take := dp[i+1]
		take.regular += c.s
		take.single++
		if spans[i].pair {
			other := dp[i+2]
			other.regular += c.p
			other.pair++
			if other.elapsed(t) < take.elapsed(t) {
				take = other
			}
		}
		for j, enabled := range spans[i].can {
			if enabled {
				other := dp[i+j+1]
				other.triple[j]++
				if other.elapsed(t) < take.elapsed(t) {
					take = other
				}
			}
		}
		take.steps = n - i
		dp[i] = take
	}
	dp[0].check()
	return dp[0]
}
func runThird(phase, path string) {
	net := unpackDraft()
	weights, blob := read(trained+"route.bin"), read("build/qwen/boot/model.sfm")
	set := retrieveFixed(phase)
	var modes []look3
	for _, base := range []candidateSetting{{name: "current", cut: .5}, {name: "price"}} {
		for _, match := range []int{0, 3, 6, 9, 6} {
			high := len(modes)%5 == 4
			name := fmt.Sprintf("%s-%d", base.name, match)
			if high {
				name += "-high"
			}
			modes = append(modes, look3{name, base, match, high})
		}
	}
	prices := []float64{218.354, 190, 170, 150, 130, 100}
	fmt.Println("opt\tpolicy\tomit\ttriple_ms\tsteps\tsingles\tmisses\tpairs\tkept_1\tkept_2\tkept_3\tproxy_ms\tproxy_tok_s\tvs_best_two_pct\tms_for_1pct\tms_for_15")
	for _, opt := range []string{"A", "D"} {
		cp := readCosts(path, opt)
		var streams [][]cost3
		oracles := []string{"price", "extended", "perfect"}
		bounds := make([][]cost3, len(oracles))
		for j := range bounds {
			bounds[j] = make([]cost3, len(prices))
		}
		for _, s := range set {
			if !strings.HasSuffix(s.Kind, "-"+opt) {
				continue
			}
			rows := events(s, &net, blob, weights)
			if len(rows)+1 != s.Tail {
				panic("invalid continuation count")
			}
			var sums []cost3
			for _, mode := range modes {
				sums = append(sums, triples(rows, s.IDs, cp, mode))
			}
			streams = append(streams, sums)
			for j, scope := range oracles {
				spans := opportunities(rows, s.IDs, cp, scope)
				for k, t := range prices {
					bounds[j][k].add(best3(spans, cp, t))
				}
			}
		}
		for omit := 0; omit <= len(streams); omit++ {
			g := make([]cost3, len(modes))
			for i, row := range streams {
				if i+1 != omit {
					for j, v := range row {
						g[j].add(v)
					}
				}
			}
			base := min(g[0].regular, g[5].regular)
			for k, t := range prices {
				if omit > 0 && t != 170 {
					continue
				}
				for j, r := range g {
					r.show(opt, modes[j].policy, omit, t, base)
				}
				if omit == 0 {
					for j, name := range oracles {
						bounds[j][k].show(opt, "oracle-"+name, 0, t, base)
					}
				}
			}
		}
	}
}
