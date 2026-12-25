package main

import (
	"fmt"
	"io"
	"math"
	"path/filepath"
)

const sources = "round.tsv,fast.tsv,hoist.tsv,even.tsv,ring.tsv,byte.tsv,ahead.tsv"

// The end jobs use uneven work assignments. Include only the longest
// worker of each launch, not the sum across the 12 workers.
func (r record) ends(base string) []program {
	p := r.variant("edge-ahead", "ahead1", "byte2")
	var downOld, downNew, downBytes int
	seen := map[string]bool{}
	for _, f := range rows(filepath.Join(base, "edge.tsv")) {
		if f.i("positions") != 2 {
			continue
		}
		op := f["part"]
		require((op == "both-end" || op == "down-end") && !seen[op], op)
		seen[op] = true
		m := 512
		if op == "down-end" {
			m = 128
			downOld = f.i("old_issues_longest")
			downNew = f.i("new_issues_longest")
		}
		require(f.i("values") == m*2*layers && f.i("bit_mismatches") == 0, op)
		p.endSavings += layers * (f.i("old_issues_longest") - f.i("new_issues_longest"))
	}
	require(len(seen) == 2, "missing edge")
	var best fields
	for _, f := range rows(filepath.Join(base, "wave.tsv")) {
		require(f.i("outputs") == 2*128*layers && f.i("mismatch") == 0 && f.i("peak_sum") == f.i("peak_first")+f.i("peak_second"), "wave")
		switch f["variant"] {
		case "baseline":
			require(downOld == f.i("peak_sum"), "baseline end")
			downBytes = f.i("load_bytes")
		case "edge":
			require(downNew == f.i("peak_sum") && downBytes == f.i("load_bytes"), "single launch")
		case "split":
			require(f.i("groups_single")+f.i("groups_pair") == 152, "wave length")
			if best == nil || f.i("peak_sum") < best.i("peak_sum") || f.i("peak_sum") == best.i("peak_sum") && f.i("load_bytes") < best.i("load_bytes") {
				best = f
			}
		default:
			panic("unknown wave")
		}
	}
	require(downBytes == 128*4864*layers*20/32 && best != nil, "end traffic")
	split := p
	split.name = "wave" + best["groups_single"] + "-ahead"
	split.endSavings += layers * (downNew - best.i("peak_sum"))
	split.extraBytes = best.i("load_bytes") - downBytes + best.i("intermediate_write_bytes")
	return []program{p, split}
}

// Use the upper end of the measured interval: this leaves more total
// time for the new main kernels. Cap only weight+scale traffic on those
// kernels, keeping overheads and the suffix separate. No MEMCLK claim.
func (r record) traffic(w io.Writer, variants []program) {
	c := r.timings["read2"]
	fmt.Fprintln(w, "program\tmain_MB_call\tmain_old_hi_ms_tok\tmain_allowed_ms_tok\tmin_effective_GB_s\told_stall_removed_pct\tcap_GB_s\tmain_single_ms\tmain_pair_ms\tmodel_ms_tok\tmodel_tok_s")
	for _, p := range variants {
		if p.endSavings == 0 {
			continue
		}
		mb := float64(p.one.tmu*12*16*4) / 1e6
		old := c.project(r.upper[0], r.upper[1])
		fixed := c.measuredMS() - old - c.project(0, float64(p.endSavings))/issuesPerMS
		allowance := target - fixed
		require(allowance > 0 && mb > 0, "invalid traffic budget")
		floor := c.project(mb, mb) / allowance
		for _, pct := range []int{0, 50, 100} {
			for _, cap := range []float64{2.5, 3, 3.2, 3.6, 4, 4.5, 5, 6.5} {
				var d [2]float64
				for i, x := range []int{r.old.one.steps - p.one.steps, r.old.two.steps - p.two.steps} {
					d[i] = math.Max(mb/cap, r.upper[i]-float64(x)/issuesPerMS-r.stall[i]*float64(pct)/100)
				}
				total := fixed + c.project(d[0], d[1])
				fmt.Fprintf(w, "%s\t%.6f\t%.5f\t%.5f\t%.5f\t%d\t%.1f\t%.5f\t%.5f\t%.5f\t%.5f\n", p.name, mb, old, allowance, floor, pct, cap, d[0], d[1], total, 1000/total)
			}
		}
	}
}
