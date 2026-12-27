//go:build qwenstudy

package main

import "testing"

func TestLensDuplicatesTiesAndLimits(t *testing.T) {
	e := lensRank(5, []int{5, 5, 4, 4, 6, 9}, func(i int) float32 {
		if i == 9 {
			return 8
		}
		return 4
	})
	if e.rank != 3 || e.gap != 4 || e.score != 4 {
		t.Fatal(e)
	}
	for _, p := range []lensPolicy{{family: "rank", limit: 3}, {family: "gap", limit: 4}, {family: "score", limit: 4}} {
		if p.rejects(e) {
			t.Fatal("equality", p)
		}
		if p.family == "score" {
			p.limit++
		} else {
			p.limit--
		}
		if !p.rejects(e) {
			t.Fatal("strict", p)
		}
	}
}

func TestLensRetakesAndChargesChecks(t *testing.T) {
	x := lensRow{placed: placed{legal: true, expect: 7, options: []proposal{{id: 7, logit: 3}}}}
	x.probe[0] = lensEvidence{id: 7, rank: 1, score: 10}
	rows := []lensRow{x, x, x, {}}
	rows[0].probe[0].score = 1
	price := [3]costs{{s: 100, m: 132, p: 136}}
	c := candidateSetting{cut: .5}
	got := lensReplay(rows, price, lensPolicy{proposal: c, layer: 6, family: "score", limit: 2})
	if got.stops != 1 || got.wrong != 1 || got.checks != 2 || got.hits != 1 || got.ms != 108+136+100+.5 {
		t.Fatal(got)
	}
	// Changing the withheld answer can only change the false-abort counter.
	rows[0].expect = 8
	y := lensReplay(rows, price, lensPolicy{proposal: c, layer: 6, family: "score", limit: 2})
	got.wrong = 0
	if y != got {
		t.Fatal("target affected decision", y)
	}
	original := lensReplay(rows, price, lensPolicy{proposal: c, family: "none"})
	control := assess([]placed{rows[0].placed, rows[1].placed, rows[2].placed, rows[3].placed}, price, c)
	if original.ms != control.ms || original.hits != control.hits || original.checks != 0 || original.proposals != control.tries {
		t.Fatal(original, control)
	}
}
