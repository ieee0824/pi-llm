//go:build qwenstudy

package main

import (
	"fmt"
	"slices"
)

func missingStudy() {
	riskMode = true
	margin := frozenMargin()
	tok := tokenizer()
	var dev []sample
	load("dev", &dev)
	ids := freqCount(12, 6)
	var rank [pieces]int
	for i, id := range ids {
		rank[id] = i
	}
	var m tails
	j := 0
	for k, s := range dev[:6] {
		if k == 0 || k == 2 || k == 5 {
			idx := 0
			if k == 2 {
				idx = 1
			} else if k == 5 {
				idx = 2
			}
			m = tails{}
			load(fmt.Sprintf("margins-%02d", idx), &m)
			j = 0
		}
		for i, t := range s.Top {
			h := s.IDs[:len(s.IDs)-s.Tail+i]
			r := m[1][j]
			j++
			if rank[t] < 6144 || slices.Contains(h, t) {
				continue
			}
			fmt.Printf("set=%d pos=%d rank=%d delta=%.3f id=%d %q after=%q\n", k, i, rank[t], margin(r.F), t, tok.Decode([]int{t}), tok.Decode(h[max(0, len(h)-4):]))
		}
	}
}
