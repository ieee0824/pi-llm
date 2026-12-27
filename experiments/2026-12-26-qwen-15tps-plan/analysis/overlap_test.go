//go:build ignore

package main

import (
	"math"
	"testing"
)

func TestOverlapModel(t *testing.T) {
	j := measuredJobs{192, 90000, 92000, 144000000}
	e := panelEstimateFor(j, 2, timeRange{750, 875})
	if gateUpBytes != 123863040 || e.observed != (timeRange{45, 46}) || e.issued != 20 ||
		e.read != (timeRange{36, 42}) || e.limit() != "read" || e.saved(false) != (timeRange{3, 10}) || e.saved(true) != (timeRange{25, 26}) {
		t.Fatal(e)
	}
	f := e
	f.issued = 43
	if f.limit() != "issue" || f.saved(false) != (timeRange{2, 3}) {
		t.Fatal(f)
	}
	// Two singles and three pairs (one miss) confirm seven tokens.
	got := overlapSpeed(500, 7, [2]int{2, 3}, [2]panelEstimate{e, f}, false)
	if math.Abs(got.lo-7000./488) > 1e-8 || math.Abs(got.hi-7000./471) > 1e-8 {
		t.Fatal(got)
	}
	f.issued = 41
	if f.limit() != "overlap" || f.saved(false) != (timeRange{3, 5}) {
		t.Fatal(f)
	}
}

func TestRejectPartialPanels(t *testing.T) {
	for _, j := range []measuredJobs{{95, 90000, 92000, 1}, {96, 90000, 89000, 1}, {96, 90000, 92000, 3600*92000 + 1}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("accepted %v", j)
				}
			}()
			panelEstimateFor(j, 1, timeRange{750, 875})
		}()
	}
}
