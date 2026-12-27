//go:build qwenstudy

package main

import (
	"math"
	"slices"
	"testing"
)

func TestAdaptScope(t *testing.T) {
	if len(adaptPolicies()) != 26 {
		t.Fatal("study design")
	}
	var o observed
	for _, hit := range []bool{true, true, false, false, true} {
		o.note(hit, 3)
	}
	if o.hits != 1 || !slices.Equal(o.history, []bool{false, false, true}) {
		t.Fatal("window")
	}
	rows := make([]placed, 40)
	prices := [3]costs{{100, 125, 125}, {100, 125, 125}, {100, 125, 125}}
	for i := range rows {
		rows[i] = placed{legal: i+1 < len(rows), expect: i % 3, options: []proposal{{id: 1, logit: -.7}}}
		if i%5 == 2 {
			rows[i].options[0].logit = 1
		}
	}
	for i, policy := range adaptPolicies() {
		r, trace := adaptEval(rows, prices, 80, policy)
		if i < 2 {
			set := candidateSetting{}
			if i == 0 {
				set.cut = .5
			}
			b := assess(rows, prices, set)
			if r.n != b.n || r.tries != b.tries || r.hits != b.hits || math.Abs(r.ms-b.ms) > 1e-6 {
				t.Fatalf("control %v %v", r, b)
			}
		}
		for j := range rows {
			changed := slices.Clone(rows)
			for k := j; k < len(rows); k++ {
				changed[k].expect = 1 - rows[k].expect
			}
			_, alt := adaptEval(changed, prices, 80, policy)
			if !slices.Equal(trace[:j+1], alt[:j+1]) {
				t.Fatalf("future leak %d %s", j, policy.name)
			}
		}
	}
}

func TestAdaptSkippedFeedback(t *testing.T) {
	rows := make([]placed, 5)
	for i := range rows {
		rows[i] = placed{legal: i < 4, expect: 1, options: []proposal{{id: 1, logit: -.8}}}
	}
	p := [3]costs{{100, 130, 130}, {}, {}}
	// First decision 0.35 < 30/80. After credit for the skipped
	// candidate, the second decision sees 0.48 and tries the pair.
	r, trace := adaptEval(rows, p, 80, adaptPolicy{perStep: true})
	if trace[0] != 'S' || trace[1] != 'T' || trace[2] != 0 || r.flagged != 3 || r.flaghits != 3 || r.hits != 2 {
		t.Fatal(r, trace)
	}
}
