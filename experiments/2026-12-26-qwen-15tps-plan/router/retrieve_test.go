//go:build qwenstudy

package main

import (
	"slices"
	"testing"
)

func TestRepeatedMaterialCountsOneVotePerAnswer(t *testing.T) {
	v := addDocument(nil, []int{0, 1, 2, 0, 1, 2, 0, 1, 2}, 0)
	if len(retrieveIndex(slices.Clone(v), 100)) != 0 {
		t.Fatal("duplicate votes in one document")
	}
	v = addDocument(v, []int{0, 1, 2}, 1)
	v = addDocument(v, []int{0, 1, 3}, 2)
	idx := retrieveIndex(v, 100)
	if len(idx) != 1 || idx[0].width != 2 || idx[0].id != 2 || idx[0].count != 2 || idx[0].total != 3 {
		t.Fatal(idx)
	}
	if !slices.Equal(idx, unpackLookup(packLookup(idx))) {
		t.Fatal("index round trip")
	}
	if len(lookups(idx, []int{0, 1})) != 1 || len(lookups(idx, []int{1, 0})) != 0 {
		t.Fatal("wrong suffix")
	}
}
func TestLookupKeepsMainVerificationAndHistory(t *testing.T) {
	rule := lookupRule{"current", 2, 2, 60, false, true}
	a := placed{prefix: []int{2, 3, 4, 8, 2, 3, 4}, legal: true, expect: 6}
	matches := []lookupEntry{{0, 8, 3, 4, 4}, {1, 7, 2, 4, 6}}
	if id, y, u := retrieve(rule, matches, a, costs{}, true); id != 7 || !y || !u {
		t.Fatal(id, y, u)
	}
	a.expect = 7
	if id, y, u := retrieve(rule, matches, a, costs{}, false); id != 8 || !y || !u {
		t.Fatal(id, y, u)
	}
	a.legal = false
	if _, y, _ := retrieve(rule, matches, a, costs{}, false); y {
		t.Fatal("asked beyond limit")
	}
	a.legal = true
	r := lookupRows([]placed{a, {legal: false}}, [][]lookupEntry{matches, nil}, [3]costs{{s: 2, m: 4, p: 3}}, rule, true)
	if r.n != 2 || r.hits != 1 || r.ms != 3 || paid(r, .1) != 3.1 {
		t.Fatal(r)
	}
}
func TestWrongLookupKeyIsRejected(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("accepted ambiguous key")
		}
	}()
	packLookup([]lookupEntry{{1, 1, 2, 3, 4}, {1, 2, 2, 4, 4}})
}
