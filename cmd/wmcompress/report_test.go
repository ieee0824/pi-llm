package main

import (
	"math"
	"strings"
	"testing"
)

func TestPairedIntervals(t *testing.T) {
	// Rows of the same author must stay together. Both authors average
	// +1 correct prediction and -0.5 nats per position, despite the outliers.
	authors := []string{"author A", "author A", "author B"}
	base := []rowScore{{hits: 10, loss: 100}, {hits: 10, loss: 100}, {hits: 5, loss: 63}}
	next := []rowScore{{hits: 0, loss: 97}, {hits: 22, loss: 40}, {hits: 6, loss: 31.5}}
	lo, hi, alo, ahi := intervals(base, next, authors)
	if lo != -.5 || hi != -.5 || math.Abs(alo-100.0/63) > 1e-12 || math.Abs(ahi-alo) > 1e-12 {
		t.Fatalf("incorrect clustered intervals %.5g %.5g %.5g %.5g", lo, hi, alo, ahi)
	}
	correct, nll := sum(next)
	if correct != 28 || math.Abs(nll-168.5/189) > 1e-12 {
		t.Fatal(correct, nll)
	}
}

func TestScoreLayout(t *testing.T) {
	a := strings.Repeat("0102", 63)
	got := parse([]byte(a+" 12 41.5\n"+a+" 0 100.1\n"), 2)
	if len(got) != 2 || len(got[0].top) != 126 || got[0].hits != 12 || got[1].hits != 0 || got[1].loss != 100.1 {
		t.Fatal(got)
	}
}

func TestWM4Variants(t *testing.T) {
	group := variants("all")
	seen := map[string]bool{}
	if len(group) != 20 {
		t.Fatalf("expected 20 fixed conditions, got %d", len(group))
	}
	for _, v := range group {
		if seen[v.Name] {
			t.Fatalf("duplicate %s", v.Name)
		}
		seen[v.Name] = true
		for _, s := range []string{"block", "fm", "row"} {
			n, f := splitModel(v.Name + "-" + s)
			if n != v.Name || f != s {
				t.Fatalf("%s-%s misparsed", v.Name, s)
			}
		}
	}
	if !seen["I8"] || !seen["Q4"] || !seen["R50-77"] || !seen["R50-123"] || !seen["FW50"] {
		t.Fatal(seen)
	}
}
