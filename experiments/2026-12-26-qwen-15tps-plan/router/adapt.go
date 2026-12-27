//go:build qwenstudy

package main

import (
	"fmt"
	"math"
	"strings"
)

type adaptPolicy struct {
	name                  string
	window                int
	split, model, perStep bool
}

type observed struct {
	history []bool
	hits    int
}

func (o *observed) note(hit bool, window int) {
	if window > 0 && len(o.history) == window {
		if o.history[0] {
			o.hits--
		}
		o.history = o.history[1:]
	}
	o.history = append(o.history, hit)
	if hit {
		o.hits++
	}
}

func adaptPolicies() []adaptPolicy {
	all := []adaptPolicy{{name: "current"}, {name: "price"}}
	for _, window := range []int{0, 8, 16} {
		for i := range 8 {
			a := adaptPolicy{window: window, split: i&1 != 0, model: i&2 != 0, perStep: i&4 != 0}
			a.name = fmt.Sprintf("w%d-%s-%s-%s", window, []string{"one", "two"}[i&1], []string{"fixed", "predicted"}[(i>>1)&1], []string{"single", "step"}[i>>2])
			all = append(all, a)
		}
	}
	return all
}

// No argument contains the current answer or the rest of the trace. Even a
// skipped proposal can be evaluated when the first output is committed.
func (a adaptPolicy) take(logit float32, past *[2]observed, c costs, step float64) (int, bool) {
	if logit > 0 {
		return -1, true
	}
	if a.name == "current" {
		return -1, false
	}
	if a.name == "price" {
		return -1, true
	}
	p := 1 / (1 + math.Exp(-float64(logit)))
	bin := 0
	if a.split && p >= .35 {
		bin = 1
	}
	prior := .35
	if a.model {
		prior = p
	}
	v := c.s
	if a.perStep {
		v = step
	}
	prob := (float64(past[bin].hits) + 4*prior) / (4 + float64(len(past[bin].history)))
	return bin, prob*(v+c.m-c.p) > c.m-c.s
}

func adaptEval(rows []placed, price [3]costs, step float64, a adaptPolicy) (result, []byte) {
	var bins [2]observed
	r := result{n: len(rows)}
	trace := make([]byte, len(rows))
	for i := 0; i < len(rows); i++ {
		c := price[min(i/64, 2)]
		p, ok := chooseProposal(rows[i], candidateSetting{}, c)
		bin, take := -1, false
		if ok {
			bin, take = a.take(p.logit, &bins, c, step)
		}
		trace[i] = 'S'
		if take {
			trace[i] = 'T'
		}
		// Nothing above sees the correctness of this or a later proposal.
		hit := ok && i+1 < len(rows) && p.id == rows[i].expect
		if bin >= 0 {
			bins[bin].note(hit, a.window)
			r.flagged++
			if hit {
				r.flaghits++
			}
		}
		if !take {
			r.ms += c.s
			continue
		}
		r.tries++
		if hit {
			r.hits++
			r.ms += c.p
			i++
		} else {
			r.ms += c.m
		}
	}
	return r, trace
}

func runAdapt(phase, path string) {
	net := unpackDraft()
	weights, blob := read(trained+"route.bin"), read("build/qwen/boot/model.sfm")
	set := retrieveFixed(phase)
	policies := adaptPolicies()
	fmt.Println("opt\tpolicy\tomit\tsteps\tproposals\thits\tsplit_n\tsplit_hits\tproxy_ms\tproxy_tok_s\tvs_best_two_pct")
	for _, mode := range []string{"A", "D"} {
		price := readCosts(path, mode)
		step := valueOfStep(path, mode, price)[3]
		var groups [][]placed
		for _, s := range set {
			if strings.HasSuffix(s.Kind, "-"+mode) {
				groups = append(groups, events(s, &net, blob, weights))
			}
		}
		for omit := 0; omit <= len(groups); omit++ {
			allResults := make([]result, len(policies))
			for idx, policy := range policies {
				var all result
				for i, rows := range groups {
					if i+1 == omit {
						continue
					}
					r, _ := adaptEval(rows, price, step, policy)
					all.add(r)
				}
				allResults[idx] = all
			}
			base := min(allResults[0].ms, allResults[1].ms)
			for idx, policy := range policies {
				all := allResults[idx]
				fmt.Printf("%s\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%.4f\t%.6f\t%.5f\n", mode, policy.name, omit, all.n, all.tries, all.hits, all.flagged, all.flaghits, all.ms, 1000*float64(all.n)/all.ms, 100*(1-all.ms/base))
			}
		}
	}
}
