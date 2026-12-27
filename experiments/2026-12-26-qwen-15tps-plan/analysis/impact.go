//go:build ignore

// What if each of the five projections could sustain the throughput of the
// very same Pi's gate job? Deliberately optimistic. This is neither the raw
// memory bus bandwidth nor a projection of the speed of unmodified hardware.
package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

type timeRange struct{ lo, hi float64 }
type gateReference [2][2]timeRange // [gate or XOR][width minus one], microseconds

func gateRanges(raw string) (res gateReference) {
	var count [2][2]int
	var best [2][2]timeRange
	var seen [2][2][8]bool
	number := func(s string) float64 {
		x, err := strconv.ParseFloat(s, 64)
		check(err == nil && x > 0 && x < 1e6, "bad H24 interval: %q", s)
		return x
	}
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	check(len(lines) == 49 && strings.HasPrefix(lines[0], "pass\twidth\tkind\tjobs\tmin_us\tmax_us\t"), "H24 reference missing or truncated")
	for _, line := range lines[1:] {
		f := strings.Split(line, "\t")
		check(len(f) == 23 && f[15] == "0" && f[16] == "2580480", "bad H24 payload, record or checksum")
		if f[0] == "0" {
			continue
		}
		pass, err := strconv.Atoi(f[0])
		check(err == nil && pass >= 1 && pass <= 2 && f[3] == "192", "bad H24 pass or jobs")
		width, err := strconv.Atoi(f[1])
		check(err == nil && width >= 1 && width <= 2, "bad H24 width")
		w := width - 1
		k := -1
		for i, name := range sweepNames {
			if name == f[2] {
				k = i
			}
		}
		check(k >= 0 && !seen[pass-1][w][k], "bad or repeated H24 name %q", f[2])
		seen[pass-1][w][k] = true
		lo, hi := number(f[4]), number(f[5])
		check(lo <= hi, "inverted H24 interval")
		if sweepSteps[k] != 0 {
			r := &best[pass-1][w]
			if r.lo == 0 {
				r.lo, r.hi = lo, hi
			}
			r.lo, r.hi = min(r.lo, lo), min(r.hi, hi)
			count[1][w]++
			continue
		}
		r := &res[0][w]
		if r.lo == 0 || lo < r.lo {
			r.lo = lo
		}
		r.hi = max(r.hi, hi)
		count[0][w]++
	}
	check(count == [2][2]int{{4, 4}, {12, 12}}, "wrong H24 set %v", count)
	for w := 0; w < 2; w++ {
		a, b := best[0][w], best[1][w]
		res[1][w] = timeRange{min(a.lo, b.lo), max(a.hi, b.hi)}
	}
	return
}

func hypotheticalMS(g statsGroup, ref [2]timeRange) timeRange {
	var sum timeRange
	for i, t := range ref {
		n := widthCount(g, i+1)
		check(n >= 0 && t.lo > 0 && t.lo <= t.hi, "invalid width count or gate reference")
		multiple := ratio(denseBytes, forwardBytes(1)/24) * ratio(n, 1000*g.steps())
		sum.lo += multiple * t.lo
		sum.hi += multiple * t.hi
	}
	return sum
}

func impactReport(rows []sample) {
	ref := gateRanges(readFile("experiments/2026-12-26-qwen-15tps-plan/tables/sweep-sweep.tsv"))
	fmt.Println("variant\topt\tpass\tsteps\tone\ttwo\tassumption\tprojected_ms\tother_ms\ttok_s\tproj_lo_ms\tproj_hi_ms\tms_short_lo\tms_short_hi\ttok_s_min\ttok_s_max")
	for _, v := range groupNames(rows) {
		for _, opt := range []string{"A", "D"} {
			for _, pass := range []int{1, 2, 3, 4, 0} {
				g := summarize(selectRows(rows, v, opt, pass, 0))
				if g.answers == 0 {
					continue
				}
				r := rates(g)
				for i, label := range []string{"gate", "read"} {
					h := hypotheticalMS(g, ref[i])
					low, high := h.lo+r.restMS, h.hi+r.restMS
					check(low > 0 && !math.IsInf(high, 0), "invalid timing")
					fmt.Printf("%s\t%s\t%d\t%d\t%d\t%d\t%s\t%.6f\t%.6f\t%.6f\t%.6f\t%.6f\t%+.6f\t%+.6f\t%.6f\t%.6f\n", v, opt, pass, g.steps(), widthCount(g, 1), widthCount(g, 2), label, r.projMS, r.restMS, 1000/(r.projMS+r.restMS), h.lo, h.hi, low-1000./15, high-1000./15, 1000/high, 1000/low)
				}
			}
		}
	}
}
