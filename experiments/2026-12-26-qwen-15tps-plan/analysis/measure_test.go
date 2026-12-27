//go:build ignore

package main

import (
	"fmt"
	"testing"
)

func TestRateIsNotAnAverageOfRates(t *testing.T) {
	rows := []sample{
		{answer: answer{s: map[string]int{"tokens": 3, "decode_us": 100000}}},
		{answer: answer{s: map[string]int{"tokens": 4, "decode_us": 300000}}},
	}
	g := summarize(rows)
	if g.steps() != 5 || g.rate() != 12.5 || g.ms() != 80 || g.answers != 2 || g.max != 20 || g.min != 10 {
		t.Fatal(g)
	}
}
func TestPhaseAccounting(t *testing.T) {
	s := map[string]int{"tokens": 6, "decode_us": 600, "proposed": 2, "verified": 1, "one_us": 200, "pair_us": 180, "miss_us": 220}
	for i := range 3 {
		for k := range 3 {
			u := fmt.Sprintf("r%d%d", i, k)
			s[u+"n"], s[u+"t"] = 0, 0
		}
	}
	s["r00n"], s["r01n"], s["r02n"] = 2, 1, 1
	s["r00t"], s["r01t"], s["r02t"] = 200, 220, 180
	for i := range 2 {
		for k := range 5 {
			for j := range 5 {
				f := fmt.Sprintf("f%d%d%d", i, k, j)
				s[f] = 0
				if j == 0 {
					s[f] = 48
				}
			}
		}
	}
	a := answer{s: s, rows: make([]record, 6)}
	verifyPhases(a, "test")
	for _, key := range []string{"r02n", "f140", "decode_us", "miss_us", "proposed"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("accepted bad %s", key)
				}
			}()
			s[key]++
			defer func() { s[key]-- }()
			verifyPhases(a, "bad")
		}()
	}
}
func TestRejectFloatBitChange(t *testing.T) {
	a := answer{s: map[string]int{"eos": 0}, rows: []record{{34, 120, "40400000", "40000000"}}}
	b := a
	requireSame(a, b, "same")
	b.rows = []record{{34, 120, "40400000", "40000001"}}
	defer func() {
		if recover() == nil {
			t.Error("changed runner-up score")
		}
	}()
	requireSame(a, b, "bad")
}

func TestCutoff(t *testing.T) {
	for _, tc := range []struct {
		a, b, c, d, f int
		ok            bool
	}{
		{100, 100, 99, 99, 100, false},
		{100, 100, 99, 98, 105, true},
		{100, 100, 99, 98, 106, false},
		{100, 100, 90, 100, 100, false},
		{101, 99, 96, 96, 100, false},
		{101, 99, 95, 96, 100, true},
	} {
		if passesCutoff(tc.a, tc.b, tc.c, tc.d, 100, tc.f) != tc.ok {
			t.Fatal(tc)
		}
	}
}
