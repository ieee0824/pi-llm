package main

import (
	"fmt"
	"path/filepath"
	"slices"
)

// Per-request least-squares slope. These neighbouring positions are not
// independent samples. The range across runs is descriptive.
func slope(rs []record, key string) float64 {
	a := avg(rs)
	var xx, xy float64
	for _, r := range rs {
		x := r["end"] - a["end"]
		xx += x * x
		xy += x * (r.sum(key) - a.sum(key))
	}
	require(xx > 0, "no context variation")
	return xy / xx
}

func legacy(dir, pi string) {
	current := readQueries(pi)
	require(len(current) == 5, "expected five requests")
	var all, exact []record
	var slopes []float64
	var matched []record
	fmt.Println("Previous Y BF16. Slopes in us per past token; times in ms. No first predictions.")
	fmt.Println("log input samples first_end last_end mean_ms attention_ms outside_ms wait_ms attention_slope")
	for _, file := range []string{"round1", "round2", "long"} {
		qs := readQueries(filepath.Join(dir, file+".log"))
		var points []record
		for _, q := range qs {
			require(q.mode == "Y" && q.reused == 0 && q.skew() <= .01, "unexpected BF16 timing")
			rs := q.rows[1:]
			if q.endARM == 1e9 && rs[0]["v3d"] == 300e6 {
				exact = append(exact, rs...)
			}
			all = append(all, rs...)
			points = append(points, rs...)
			if len(q.input) == 7 {
				matched = append(matched, rs[:5]...)
			}
			a := avg(rs)
			s := slope(rs, "attention")
			slopes = append(slopes, s)
			fmt.Printf("%s %d %d %.0f %.0f %.3f %.3f %.3f %.3f %.3f\n", file, len(q.input), len(rs), rs[0]["end"], rs[len(rs)-1]["end"], a["elapsed"]/1e3, a["attention"]/1e3, a["outside"]/1e3, a["wait"]/1e3, s)
		}
		fmt.Printf("%s pooled slope %.3f\n", file, slope(points, "attention"))
	}
	require(len(all) == 243 && len(matched) == 10, "incomplete previous dataset")
	slices.Sort(slopes)
	fmt.Printf("exact clock readings only: %d points, pooled slope %.3f\n", len(exact), slope(exact, "attention"))
	fmt.Printf("previous %d requests %d points slope_range=%.3f..%.3f median=%.3f pooled=%.3f\n", len(slopes), len(all), slopes[0], slopes[len(slopes)-1], slopes[len(slopes)/2], slope(all, "attention"))
	fmt.Println("Positions 8 to 12, same lengths but different questions. Two series of five for each.")
	fmt.Println("format total_ms attention_ms outside_ms wait_ms unpack_ms slope_us avg_rate")
	fresh := slices.Concat(current[0].rows[1:], current[4].rows[1:])
	show := func(which string, rs []record) {
		a := avg(rs)
		fmt.Printf("%s %.4f %.4f %.4f %.4f %.4f %.4f %.5f\n", which, a["elapsed"]/1e3, a["attention"]/1e3, a["outside"]/1e3, a["wait"]/1e3, a["unpack"]/1e3, slope(rs, "attention"), 1e6/a["elapsed"])
	}
	show("BF16", matched)
	show("K8V7", fresh)
	fmt.Printf("difference_ms=%.4f attention_ms=%.4f outside_ms=%.4f\n", (avg(fresh)["elapsed"]-avg(matched)["elapsed"])/1e3, (avg(fresh)["attention"]-avg(matched)["attention"])/1e3, (avg(fresh)["outside"]-avg(matched)["outside"])/1e3)
}
