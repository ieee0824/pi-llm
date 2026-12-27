//go:build ignore

package main

import "fmt"

// H31. Keep the measured instruction stream, width mix and all time
// outside the four main gate/up panels. A paired job reads the payload
// once even if the proposed token is eventually rejected.
type panelEstimate struct {
	observed, read timeRange // ms per full forward
	issued         float64   // all 12 workers busy at the measured clock
}

const gateUpBytes = 2 * 24 * 4608 * 896 * 20 / 32

func panelEstimateFor(j measuredJobs, calls int, readUS timeRange) panelEstimate {
	check(calls > 0 && j[0] == 96*calls && j[2] >= j[1] && j[1] > 0 && j[3] > 0 && j[3] <= 3600*j[2], "bad four-panel counters")
	check(readUS.lo > 0 && readUS.hi >= readUS.lo, "invalid sweep")
	return panelEstimate{
		timeRange{ratio(j[1], 1000*calls), ratio(j[2], 1000*calls)},
		timeRange{readUS.lo * 48 / 1000, readUS.hi * 48 / 1000},
		ratio(j[3], 3600000*calls),
	}
}

func (e panelEstimate) limit() string {
	switch {
	case e.read.lo > e.issued:
		return "read"
	case e.read.hi < e.issued:
		return "issue"
	default:
		return "overlap"
	}
}

// Replace an entire measured interval, without ever subtracting overlapping
// stall-counter values. A faster observed interval gives a smaller saving.
func (e panelEstimate) saved(noRead bool) timeRange {
	t := e.read
	if noRead {
		t = timeRange{}
	}
	return timeRange{e.observed.lo - max(e.issued, t.hi), e.observed.hi - max(e.issued, t.lo)}
}

func overlapSpeed(baseMS float64, steps int, calls [2]int, panels [2]panelEstimate, noRead bool) timeRange {
	check(steps > 0 && calls[0]+calls[1] <= steps && calls[0]+2*calls[1] >= steps, "bad step or pair count")
	lo, hi := baseMS, baseMS
	for i, n := range calls {
		s := panels[i].saved(noRead)
		lo -= float64(n) * s.hi
		hi -= float64(n) * s.lo
	}
	check(lo > 0 && hi >= lo, "inconsistent panel and decode times")
	return timeRange{float64(steps) * 1000 / hi, float64(steps) * 1000 / lo}
}

func overlapReport(rows []sample) {
	checkDiagnostic(rows, "serial")
	ref := gateRanges(readFile("experiments/2026-12-26-qwen-15tps-plan/tables/sweep-sweep.tsv"))[1]
	fmt.Println("pass\twidth\tcalls\tsteps\tB_call\tobserved_lo_ms\tobserved_hi_ms\tread_lo_ms\tread_hi_ms\tissue_ms\tcrossover_GB_s\tlonger\tobserved_tok_s\tboth_tok_s_lo\tboth_tok_s_hi\tfree_read_tok_s_lo\tfree_read_tok_s_hi")
	for _, pass := range []int{1, 2, 0} {
		a := summarize(selectRows(rows, "concur", "D", pass, 0))
		b := summarize(selectRows(rows, "serial", "D", pass, 0))
		var calls [2]int
		var estimates [2]panelEstimate
		for i := range calls {
			n := widthCount(a, i+1)
			par, seq := panelCosts(a, i+1), panelCosts(b, i+1)
			check(n == widthCount(b, i+1) && par[4][3] == seq[4][3], "H26 instruction stream differs")
			calls[i] = n
			estimates[i] = panelEstimateFor(par[4], n, ref[i])
		}
		base := float64(a.s["decode_us"]) / 1000
		both := overlapSpeed(base, a.steps(), calls, estimates, false)
		free := overlapSpeed(base, a.steps(), calls, estimates, true)
		for i, e := range estimates {
			fmt.Printf("%d\t%d\t%d\t%d\t%d\t%.6f\t%.6f\t%.6f\t%.6f\t%.6f\t%.6f\t%s\t%.6f\t%.6f\t%.6f\t%.6f\t%.6f\n",
				pass, i+1, calls[i], a.steps(), gateUpBytes, e.observed.lo, e.observed.hi, e.read.lo, e.read.hi, e.issued,
				gateUpBytes/e.issued/1e6, e.limit(), float64(a.steps())*1000/base, both.lo, both.hi, free.lo, free.hi)
		}
	}
}
