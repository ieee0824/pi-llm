package main

import (
	"math"
	"slices"
	"strings"
	"testing"
)

// Check the reconstruction against the firmware's separate decode timer.
// Each PROFILE interval must be counted once even when the QPU was busy.
func TestBoardTimeBudget(t *testing.T) {
	q := readQueries("../2026-12-24-sarashina-kv2048-ram/pi.log")
	if len(q) != 5 || len(q[0].rows) != 6 || len(q[3].rows) != 7 {
		t.Fatal("unexpected number of predictions")
	}
	for i, s := range []struct {
		idx int
		us  int
	}{{0, 1908622}, {3, 24186219}, {4, 1909188}} {
		sum := 0.
		for _, p := range q[s.idx].rows[1:] {
			sum += p.sum("attention wait collect prep gate unpack cpu rest")
		}
		if sum != float64(s.us) {
			t.Errorf("request %d total=%.0f", i, sum)
		}
	}
	short, long := avg(q[0].rows[1:]), avg(q[3].rows[1:6])
	if math.Abs(long["outside"]-short["outside"]-306.8) > .01 {
		t.Fatal("outside-attention time changed")
	}
	if short["end"] != 10 || long["end"] != 2044 || short["wait"] <= short["attention"] || long["attention"] <= long["wait"] {
		t.Fatal("timing or position mismatch")
	}
	if q[1].rows[0]["calls"] != 30745 || q[2].rows[0]["calls"] != 265 || !slices.Equal(q[1].tokens, q[2].tokens) {
		t.Fatal("cold/warm accounting")
	}
}

func TestClockSkewIsNotTreatedAsCompute(t *testing.T) {
	p := readQueries("interrupted-probe.log")
	b := readQueries("interrupted-control.log")
	var rejected []int
	for i, r := range p {
		if !slices.Equal(r.tokens, b[i].tokens) {
			t.Fatalf("outputs %d", i)
		}
		if r.skew() > .01 || b[i].skew() > .01 {
			rejected = append(rejected, i+1)
		}
	}
	if !slices.Equal(rejected, []int{8, 9}) {
		t.Fatal(rejected)
	}
}

func TestCompletedRun(t *testing.T) {
	p := readQueries("probe.log")
	b := readQueries("control.log")
	compare(p, b) // Includes every input, reuse count, selected and runner-up score bit.
	for i := range p {
		if p[i].skew() > .01 || b[i].skew() > .01 {
			t.Fatalf("request %d has an unreliable timer", i+1)
		}
	}
}

func TestGridFormats(t *testing.T) {
	virtual := formats("format-icount.log", true)
	for _, name := range []string{"format.log", "format-2.log", "format-3.log", "format-4.log", "format-5.log"} {
		t.Run(name, func(t *testing.T) {
			// Checks all trial orders and output CRCs against the same reference.
			reportFormats(formats(name, false), virtual)
		})
	}
}

func TestLayerCrossover(t *testing.T) {
	var ref []string
	for _, file := range []string{"prefix-mismatch.log", "interrupted-probe.log", "probe.log", "icount.log"} {
		var signatures []string
		scan(file, func(w []string) {
			if w[0] != "KVPROBE" {
				return
			}
			signatures = append(signatures, strings.Join(w[1:5], " ")+" "+w[len(w)-1])
		})
		if len(signatures) != 162 || ref != nil && !slices.Equal(ref, signatures) {
			t.Fatal("conditions or output CRC changed", file)
		}
		ref = signatures
	}
}

func TestOpportunityBounds(t *testing.T) {
	// A single 1,280 x 1,280 tile uses 80 bundles across 12 workers.
	// At least one must process seven bundles. Rounding down to six
	// bundles per worker would underestimate this kernel.
	f := frame{"q_proj", 1280, 1280, 64}
	p := map[int]slots{1: {126, 23, 18, 10, 27}}
	var c cost
	c.add(f, 1, p)
	if c.longest != 27+7*(10+18+23*20+40*126) || c.conversion != 7*40*64 || c.mac != 1280*1280 || c.scales != 1280*20 {
		t.Fatal(c)
	}
	if vectorWidth(1) != 1 || vectorWidth(6) != 2 || vectorWidth(7) != 4 || vectorWidth(16) != 4 {
		t.Fatal("prefill width")
	}
}
