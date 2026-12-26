//go:build qwf

package main

import (
	"fmt"
	"slices"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// Separate the change to the probability model from the effect of
// factorising the interior digits. Excluded from split page selection.
const controlTag = 50

func init() {
	must(controlTag >= firstSplit+len(profiles), "colliding control tag")
	commands["controlled"] = controlled
}

func controlled(_ []string) {
	model := original()
	plan := readPrices("best")
	input := openData(path("best.qrs"), false)
	same, tuned := startWriter("same4", model), startWriter("tune4", model)
	n := 0
	var wins, ties [2]int
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			v := input.get(t.Rows * 2)
			for _, w := range []*writer{same, tuned} {
				w.add(v)
				w.vectors += len(v)
			}
			continue
		}
		blocks(model, t, func(row, m, k int, raw, sc []byte) {
			pg := page{t, row, m, k, sc, nil}
			mult, v := input.chunk()
			codec, _ := profile(v[0])
			must((codec == "ends" || codec == "tune") && len(v) == plan[n].total, "expected split with both extrema")
			if t.Key == q.Emb && mult[0] == 3 {
				p := mult[1:]
				pg.refs = decodeRefs(&p, row, m, k/q.G)
			}
			a := codes(raw, m, k)
			cfgs := trialConfigs(len(a))
			must(slices.Contains(cfgs, v[1]), "unsupported split configuration")
			var best []byte
			var cost parts
			for _, cfg := range cfgs {
				x, c := packEnds(pg, a, 4, cfg)
				if cfg == v[1] {
					must(c.Position == plan[n].Position, "position byte count changed")
					same.putPage(pg, mult, append([]byte{controlTag}, x...), c, plan[n].ref)
					if len(v) < len(x)+1 {
						wins[0]++
					} else if len(v) == len(x)+1 {
						ties[0]++
					}
				}
				if best == nil || len(x) < len(best) {
					best, cost = x, c
				}
			}
			tuned.putPage(pg, mult, append([]byte{controlTag}, best...), cost, plan[n].ref)
			if len(v) < len(best)+1 {
				wins[1]++
			} else if len(v) == len(best)+1 {
				ties[1]++
			}
			n++
			if n%75 == 0 {
				fmt.Println("checked", n, "of 339 pages")
			}
		})
	}
	must(n == 339 && len(input.data) == 0, "incomplete paired control")
	for j, w := range []*writer{same, tuned} {
		w.closeAndCheck(model)
		fmt.Printf("%s %s split wins %d ties %d loses %d\n", w.label, digest(path(w.label+".qrs")), wins[j], ties[j], n-wins[j]-ties[j])
	}
}
