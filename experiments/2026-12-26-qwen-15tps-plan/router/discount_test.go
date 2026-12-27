//go:build qwenstudy

package main

import (
	"slices"
	"testing"
)

func TestDraftDiscount(t *testing.T) {
	ids := []int{11, 12, 13, 11}
	input := []float32{-2, 2, 3, 7}
	// IDs 11 and 12 follow the same trigram, 11 twice. The final class
	// shares its sentinel with a valid ID to check it can never be marked.
	text := []int{1, 2, 3, 11, 1, 2, 3, 12, 1, 2, 3, 11, 1, 2, 3}
	for _, tc := range []struct {
		rule   discountRule
		opt    string
		prefix []int
		want   []float32
	}{
		{discountRule{"signed", 125}, "-D", text, []float32{-2.5, 1.6, 3, 7}},
		{discountRule{"subtract", 50}, "-D", text, []float32{-2.5, 1.5, 3, 7}},
		{discountRule{"signed", 125}, "-A", text, input},
		{discountRule{"signed", 125}, "-D", text[:3], input},
		{discountRule{}, "-D", text, input},
	} {
		got := slices.Clone(input)
		applyDraftPenalty(tc.rule, tc.opt, tc.prefix, ids, got)
		if !slices.Equal(tc.want, got) {
			t.Fatal(got, tc)
		}
	}
}

func TestDiscountCounts(t *testing.T) {
	var r discountRun
	x := placed{legal: true, expect: 3, options: []proposal{{id: 3, logit: 3}}}
	r.include([]placed{x, x, x, x, {}}, [3]costs{{s: 100, m: 130, p: 136}}, discountSetting{discountRule{"signed", 120}, candidateSetting{cut: .5}})
	if r.checks != 2 || r.hits != 2 || r.ms != 372 || r.msPaid < 372.0999 || r.msPaid > 372.1001 {
		t.Fatal(r)
	}
}
