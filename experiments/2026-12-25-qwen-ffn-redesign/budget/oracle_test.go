package main

import "testing"

func TestProposalHistory(t *testing.T) {
	h := []int{1, 2, 9, 7, 1, 2, 5, 1, 2}
	if !viaHistory(h, 7, 6, 5) || viaHistory(h, 7, 6, 9) || !viaHistory(h, 7, 6, 6) || !viaHistory(h, 0, 6, 9) {
		t.Fatal("history, recent or runner")
	}
}
func TestOraclePairs(t *testing.T) {
	var b bounds
	b.record([]int{0, 0, 3, 1, 2})
	b.record([]int{0})
	b.record([]int{2, 1, 1, 0})
	if b.steps != 10 || b.pairs != [4]int{1, 3, 4, 4} || b.coverage != [4]int{2, 5, 6, 7} {
		t.Fatal(b)
	}
}
