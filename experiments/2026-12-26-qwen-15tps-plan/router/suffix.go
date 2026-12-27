//go:build qwenstudy

package main

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// Only observed follower IDs are counted, never the draft itself.
// The query can include hypothetical tokens without extending history.
func observedNext(history, query []int, strong bool) (int, float64) {
	for l := min(12, len(query), len(history)-1); l >= 2; l-- {
		window := query[len(query)-l:]
		freq := map[int]int{}
		count, best, winner := 0, 0, 0
		for i := l; i < len(history); i++ {
			if !slices.Equal(window, history[i-l:i]) {
				continue
			}
			id := history[i]
			freq[id]++
			count++
			if freq[id] >= best {
				best = freq[id]
				winner = id
			}
		}
		if count > 0 {
			prior := 1.
			if strong && l >= 4 {
				prior = .25
			}
			return winner, float64(best) / (float64(count) + prior)
		}
	}
	return 0, 0
}

type future struct {
	name        string
	depth       int
	strong, cap bool
}

func nextPrice(history []int, proposalID int, cp costs, f future) float64 {
	value := cp.s
	if f.depth == 0 {
		return value
	}
	// Appending to an arena backed by the replay must never overwrite
	// the next observed ID, even if the capacity of history is large.
	query := append(history[:len(history):len(history)], proposalID)
	q := [3]float64{}
	for j := 0; j < f.depth; j++ {
		tok, p := observedNext(history, query, f.strong)
		if p == 0 {
			break
		}
		q[j] = p
		query = append(query, tok)
	}
	for j := f.depth - 1; j >= 0; j-- {
		value = min(cp.s, cp.m+q[j]*(cp.p-cp.m-value))
	}
	return value
}

func policy(rows []placed, costs [3]costs, f future) result {
	if f.name == "current" {
		return assess(rows, costs, candidateSetting{cut: .5})
	}
	r := result{n: len(rows)}
	for i := 0; i < len(rows); i++ {
		row := rows[i]
		cp := costs[min(i/64, 2)]
		p, goNow := chooseProposal(row, candidateSetting{}, cp)
		if goNow && f.depth > 0 {
			v := nextPrice(row.prefix, p.id, cp, f)
			cut := (cp.m - cp.s) / (cp.m - cp.p + v)
			if f.cap {
				cut = min(.5, cut)
			}
			goNow = cut < 1 && cut > 0 && p.logit > float32(math.Log(cut/(1-cut)))
		}
		if !goNow {
			r.ms += cp.s
			continue
		}
		r.tries++
		if i+1 < len(rows) && p.id == row.expect {
			r.hits++
			r.ms += cp.p
			i++
		} else {
			r.ms += cp.m
		}
	}
	return r
}

func runSuffix(phase, path string) {
	net := unpackDraft()
	weights, blob := read(trained+"route.bin"), read("build/qwen/boot/model.sfm")
	set := retrieveFixed(phase)
	choices := []future{{name: "current"}, {name: "price"}}
	for _, strong := range []bool{false, true} {
		tag := "normal"
		if strong {
			tag = "strong"
		}
		choices = append(choices, future{tag + "-1", 1, strong, false}, future{tag + "-3", 3, strong, false}, future{tag + "-cap", 1, strong, true})
	}
	fmt.Println("opt\tstrategy\texcept\tsteps\tproposed\thits\tms\tproxy_tok_s\tsave_vs_best_pct")
	for _, opt := range []string{"A", "D"} {
		table := readCosts(path, opt)
		var totals [][]result
		for _, s := range set {
			if !strings.HasSuffix(s.Kind, "-"+opt) {
				continue
			}
			rows := events(s, &net, blob, weights)
			line := make([]result, len(choices))
			for j, f := range choices {
				line[j] = policy(rows, table, f)
			}
			totals = append(totals, line)
		}
		for omit := 0; omit <= len(totals); omit++ {
			g := make([]result, len(choices))
			for i, trial := range totals {
				if i+1 != omit {
					for j, v := range trial {
						g[j].add(v)
					}
				}
			}
			ref := min(g[0].ms, g[1].ms)
			for j, v := range g {
				fmt.Printf("%s\t%s\t%d\t%d\t%d\t%d\t%.4f\t%.6f\t%.5f\n", opt, choices[j].name, omit, v.n, v.tries, v.hits, v.ms, 1000*float64(v.n)/v.ms, 100*(1-v.ms/ref))
			}
		}
	}
}
