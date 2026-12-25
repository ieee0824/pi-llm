package main

import (
	"fmt"
	"io"
	"math"
	"path/filepath"
)

// One decode call uses the same weight planes for one or two positions.
// The three disjoint sections execute in succession and may have very
// different ratios of fetched bytes to issued arithmetic.
const (
	mainSection = iota
	upEnd
	downEnd
)
const (
	inWidth     = 896
	hidden      = 4864
	prefixRows  = 4608
	downMain    = 768
	variantName = "edge-vfp-octave2"
)

type ceilingProfile struct {
	mix                 counts
	nonFF, observedMain float64
	// cycles converted to milliseconds per section and width, on 24 layers
	issue [2][3]float64
}

func bytesBySection() [3]int {
	return [3]int{
		(prefixRows*2*inWidth + downMain*hidden) * layers * 5 / 8,
		(hidden - prefixRows) * 2 * inWidth * layers * 5 / 8,
		(inWidth - downMain) * hidden * layers * 5 / 8,
	}
}

func readCeiling(base string) ceilingProfile {
	return readProfile(base, variantName, variantName, "octave.tsv", [2]string{"flow1", "octave2"})
}

func spanProfile(base string) ceilingProfile {
	return readProfile(base, "ffn-span-release", "suf3-edge-vfp-span2", "span.tsv", [2]string{"span1", "span2"})
}

func readProfile(base, development, diagnostic, table string, kernels [2]string) ceilingProfile {
	var c ceilingProfile
	for _, f := range rows(filepath.Join(base, "development.tsv")) {
		if f["name"] != development {
			continue
		}
		require(c.mix.us == 0 && f.i("answers") == 5, "development")
		c.mix.tokens = f.i("post_first")
		c.mix.pair = f.i("proposed")
		c.mix.confirmed = f.i("verified")
		c.mix.single = c.mix.tokens - c.mix.pair - c.mix.confirmed
		c.mix.us = f.i("decode_us")
		c.nonFF = f.f("rest_ms")
	}
	require(c.mix.single == 76 && c.mix.pair == 103 && c.mix.tokens == 263, "mix")
	var n int
	var steps [2]int
	for _, f := range rows(filepath.Join(base, table)) {
		j := f.i("width") - 1
		// The labels identify the gate and up schedule. In the selected
		// two-position schedules the down projection still uses fold2.
		if f["program"] != kernels[j] {
			continue
		}
		require(f.i("bit_mismatches") == 0, "main bits")
		steps[j] += f.i("steps_job") * layers
		n++
	}
	require(n == 6, "main sections")
	for j, s := range steps {
		c.issue[j][mainSection] = float64(s) / issuesPerMS
	}
	for _, f := range rows(filepath.Join(base, "edge.tsv")) {
		j := f.i("positions") - 1
		part := upEnd
		if f["part"] == "down-end" {
			part = downEnd
		}
		column := "old_issues_longest"
		if j == 1 {
			column = "new_issues_longest"
		}
		require(f.i("bit_mismatches") == 0 && c.issue[j][part] == 0, "end bits")
		c.issue[j][part] = float64(f.i(column)*layers) / issuesPerMS
	}
	var hi [2]float64
	for _, f := range rows(filepath.Join(base, "widths.tsv")) {
		if f["name"] != diagnostic {
			continue
		}
		i := f.i("width") - 1
		require(math.Abs(c.issue[i][0]-f.f("exec_ms")) < 1e-5, "counter cross-check")
		hi[i] = f.f("hi_ms")
		require(hi[i] > 0 && c.issue[i][1] > 0 && c.issue[i][2] > 0, "missing cost")
	}
	require(hi[0] > 0 && hi[1] > 0, "missing diagnostics")
	c.observedMain = c.mix.project(hi[0], hi[1])
	return c
}

func (c ceilingProfile) model(gbps, issueFactor float64) (main, all float64) {
	var m, t [2]float64
	for w, row := range c.issue {
		for section, b := range bytesBySection() {
			read := float64(b) / 1e6 / gbps // decimal GB/s
			duration := max(read, issueFactor*row[section])
			if section == mainSection {
				m[w] = duration
			}
			t[w] += duration
		}
	}
	return c.mix.project(m[0], m[1]), c.mix.project(t[0], t[1])
}
func writeCeiling(w io.Writer, base string) {
	writeModel(w, readCeiling(base))
}
func writeModel(w io.Writer, c ceilingProfile) {
	fmt.Fprintln(w, "GB_s\tissue_fraction\tmain_ms\ttail_ms\tother_ms\tmain_only_tok_s\tidealized_ms\tidealized_tok_s\tms_over_target")
	for _, b := range []float64{3, 3.2, 3.4, 3.6, math.Inf(1)} {
		for _, f := range []float64{1, .9, .8, 0} {
			if math.IsInf(b, 1) && f == 0 {
				continue
			}
			main, all := c.model(b, f)
			duration := c.nonFF + all
			fixed := c.mix.measuredMS() - c.observedMain + main
			fmt.Fprintf(w, "%.1f\t%.1f\t%.5f\t%.5f\t%.5f\t%.5f\t%.5f\t%.5f\t%+.5f\n", b, f, main, all-main, c.nonFF, 1000/fixed, duration, 1000/duration, duration-target)
		}
	}
}

// Even a perfect dispatcher cannot combine the two winners for free
// when they require incompatible layouts. Use the upper endpoint of
// each counter interval, then repeat with lower endpoints for sensitivity.
func writeChoice(w io.Writer, base string) {
	c := spanProfile(base)
	table := rows(filepath.Join(base, "widths.tsv"))
	fmt.Fprintln(w, "timer\tone_schedule\tone_ms\ttwo_schedule\ttwo_ms\tspan_main_ms_tok\tfree_choice_ms_tok\tgain_ms_tok\tmodeled_tok_s")
	for _, col := range []string{"hi_ms", "lo_ms"} {
		var best, ref [2]float64
		var name [2]string
		for _, f := range table {
			j := f.i("width") - 1
			v := f.f(col)
			require(v > 0 && f.i("calls") == [2]int{24, 53}[j], "width samples")
			if f["name"] == "suf3-edge-vfp-span2" {
				ref[j] = v
			}
			if best[j] == 0 || v < best[j] {
				best[j] = v
				name[j] = f["name"]
			}
		}
		original, chosen := c.mix.project(ref[0], ref[1]), c.mix.project(best[0], best[1])
		require(ref[0] > 0 && ref[1] > 0 && chosen <= original, "missing baseline width")
		fmt.Fprintf(w, "%s\t%s\t%.5f\t%s\t%.5f\t%.5f\t%.5f\t%.5f\t%.6f\n", col, name[0], best[0], name[1], best[1], original, chosen, original-chosen, 1000/(c.mix.measuredMS()-original+chosen))
	}
}
