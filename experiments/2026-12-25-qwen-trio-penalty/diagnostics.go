package main

import (
	"fmt"
	"math"
	"strings"
)

// These post-hoc checks are descriptive. The primary analysis remains
// pooled rep-4 and pooled throughput in summary.tsv.
const diagnosticHeader = "run\tsubset\tcondition\tquestions\tlower\tequal\thigher\tmean_answer_rep4_pct\tpooled_rep4_pct\tcommon_rep4_pct\tdelta_pp_vs_A\tomit_one_min_pp\tomit_one_max_pp\tdecode_tok_s\taccept_pct\tsecond_pct\tforwards\tus_per_forward\tidentical_steps\tidentical_A_tok_s\tidentical_test_tok_s\tduplicates_16\twindows_16\trep16_pct\n"

// Unlike loop(), allow intervening tokens between copies. The penalty
// itself only scores individual IDs or repeated four-token windows.
func rep16(ids []int) (int, int) {
	total := max(len(ids)-15, 0)
	seen := make(map[[16]int]struct{}, total)
	for i := 0; i < total; i++ {
		seen[[16]int(ids[i:i+16])] = struct{}{}
	}
	return total - len(seen), total
}

// Compare timing on the longest identical output prefix, excluding the
// first token, the first differing ID and EOS. A pair can straddle the
// boundary; this is not an estimate of an isolated kernel's running time.
func identical(a, b answer) (steps, usA, usB int) {
	n := 0
	for n < min(len(a.ids), len(b.ids)) && a.ids[n] == b.ids[n] {
		n++
	}
	if n < 2 {
		return
	}
	return n - 1, a.elapsed[n-1] - a.elapsed[0], b.elapsed[n-1] - b.elapsed[0]
}

func diagnose(w *strings.Builder, stage, name string, runs map[string]answer, first, last int) {
	for _, c := range "ABCD" {
		var base, this group
		var omit [][4]int
		var lower, equal, steps, usA, usB, longDup, longWindows int
		var mean float64
		for n := first; n <= last; n++ {
			key := fmt.Sprintf("%d-", n)
			a, b := runs[key+"A"], runs[key+string(c)]
			size := len(a.ids)
			for _, test := range "BCD" {
				size = min(size, len(runs[key+string(test)].ids))
			}
			base.add(a, size)
			this.add(b, size)
			ad, aw := rep4(a.ids)
			bd, bw := rep4(b.ids)
			ld, lw := rep16(b.ids)
			longDup, longWindows = longDup+ld, longWindows+lw
			check(aw > 0 && bw > 0, "undefined rep4 on %s %s %c", stage, key, c)
			omit = append(omit, [4]int{ad, aw, bd, bw})
			mean += 100 * ratio(bd, bw)
			if bd*aw < ad*bw {
				lower++
			} else if bd*aw == ad*bw {
				equal++
			}
			s, x, y := identical(a, b)
			steps, usA, usB = steps+s, usA+x, usB+y
		}
		lo, hi := math.Inf(1), math.Inf(-1)
		for _, r := range omit {
			diff := 100 * (ratio(this.dup-r[2], this.windows-r[3]) - ratio(base.dup-r[0], base.windows-r[1]))
			lo, hi = min(lo, diff), max(hi, diff)
		}
		rep := 100 * ratio(this.dup, this.windows)
		forwards := this.steps - this.hits
		fmt.Fprintf(w, "%s\t%s\t%c\t%d\t%d\t%d\t%d\t%.4f\t%.4f\t%.4f\t%.4f\t%.4f\t%.4f\t%.6f\t%.4f\t%.4f\t%d\t%.2f\t%d\t%.6f\t%.6f\t%d\t%d\t%.4f\n",
			stage, name, c, this.count, lower, equal, this.count-lower-equal, mean/float64(this.count),
			rep, 100*ratio(this.prefixDup, this.prefixWindows), rep-100*ratio(base.dup, base.windows), lo, hi,
			1e6*ratio(this.steps, this.us), 100*ratio(this.hits, this.proposed), 100*ratio(this.hits, this.steps),
			forwards, ratio(this.us, forwards), steps, 1e6*ratio(steps, usA), 1e6*ratio(steps, usB),
			longDup, longWindows, 100*ratio(longDup, longWindows))
	}
}
