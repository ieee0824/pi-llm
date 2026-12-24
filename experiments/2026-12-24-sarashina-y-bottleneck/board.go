package main

import (
	"fmt"
	"slices"
	"strings"
)

func board(q []query) {
	require(len(q) == 5, "expected 5 completed requests")
	for i, n := range []int{7, 2047, 2047, 2041, 7} {
		require(q[i].endARM == 1e9, "K8V7 ARM frequency changed")
		for _, r := range q[i].rows {
			require(r["v3d"] == 300e6, "K8V7 GPU frequency changed")
		}
		require(q[i].mode == "Y" && len(q[i].input) == n && q[i].reused == []int{0, 0, 2046, 2035, 0}[i] && len(q[i].rows) == []int{6, 1, 1, 7, 6}[i], "unexpected query %d", i)
	}
	require(slices.Equal(q[0].tokens, q[4].tokens) && slices.Equal(q[1].tokens, q[2].tokens), "replayed turn changed")
	for i, key := range q[0].tokens {
		require(strings.Fields(key)[0] == strings.Fields(q[3].tokens[i])[0], "unmatched token at %d", i)
	}
	fmt.Println("Y Pi Zero W. All timings below are milliseconds except rates, slopes and percentages.")
	fmt.Println("request input reuse count first decode total wall wall-total")
	for i, t := range q {
		first := t.rows[0]["elapsed"]
		total := 0.
		for _, r := range t.rows {
			total += r["elapsed"]
		}
		fmt.Printf("%d %d %d %d %.3f %.3f %.3f %.3f %.3f\n", i+1, len(t.input), t.reused, len(t.rows), first/1e3, (total-first)/1e3, total/1e3, float64(t.wall)/1e3, (float64(t.wall)-total)/1e3)
	}
	fmt.Println("\nMeans per prediction. GPU and overlap are non-additive intervals. embed is included in unpack.")
	fmt.Println("set samples t_min t_mean t_max attention attn% wait wait% unpack embed prep collect gate rest outside gpu_lo gpu_hi overlap_lo overlap_hi")
	show := func(label string, rs []record) record {
		p := avg(rs)
		t := values(rs, "elapsed")
		fmt.Printf("%s %d %.3f %.3f %.3f %.3f %.3f %.3f %.3f", label, len(rs), t[0]/1e3, p["elapsed"]/1e3, t[len(t)-1]/1e3, p["attention"]/1e3, 100*p["attention"]/p["elapsed"], p["wait"]/1e3, 100*p["wait"]/p["elapsed"])
		for _, k := range strings.Fields("unpack embed prep collect gate rest outside gpu_lo gpu_hi overlap_lo overlap_hi") {
			fmt.Printf(" %.3f", p[k]/1e3)
		}
		fmt.Println()
		return p
	}
	start := show("first7", []record{q[0].rows[0], q[4].rows[0]})
	pre := show("cold2047", q[1].rows)
	warm := show("reuse2046", q[2].rows)
	edit := show("edit6", q[3].rows[:1])
	short := show("short2-6", q[0].rows[1:])
	after := show("after2-6", q[4].rows[1:])
	long := show("long2-6", q[3].rows[1:6])
	show("long2-7", q[3].rows[1:])
	delta := long["elapsed"] - short["elapsed"]
	growth := long["attention"] - short["attention"]
	fmt.Printf("\nIdentical selected IDs at positions 2-6, matched to first short run\n")
	fmt.Printf("elapsed_delta=%.4f attention_delta=%.4f explained=%.5f%% outside_delta=%.4f wait_delta=%.4f\n", delta/1e3, growth/1e3, 100*growth/delta, (delta-growth)/1e3, (long["wait"]-short["wait"])/1e3)
	fmt.Printf("short_before=%.6f short_after=%.6f long_matched=%.6f tokens/s. cold/warm first=%.3fx\n", 1e6/short["elapsed"], 1e6/after["elapsed"], 1e6/long["elapsed"], pre["elapsed"]/warm["elapsed"])
	fmt.Println("Within-window slopes (us/position, descriptive only):")
	for _, rs := range [][]record{q[0].rows[1:], q[4].rows[1:], q[3].rows[1:]} {
		fmt.Printf("  %.0f..%.0f %.3f\n", rs[0]["end"], rs[len(rs)-1]["end"], slope(rs, "attention"))
	}
	fmt.Println("\nIsolated 50% time reduction, all other exposed time unchanged. Not measured speedups.")
	fmt.Println("set attention_x wait_x unpack_x prep_x collect_x gate_x")
	for _, s := range []struct {
		name string
		p    record
	}{{"short", short}, {"long", long}, {"prefill", pre}} {
		fmt.Print(s.name)
		for _, k := range strings.Fields("attention wait unpack prep collect gate") {
			fmt.Printf(" %.5f", s.p["elapsed"]/(s.p["elapsed"]-s.p[k]*.5))
		}
		fmt.Println()
	}
	slope := growth / (long["end"] - short["end"])
	base := short["attention"] - slope*short["end"]
	outside := short["outside"]
	fmt.Printf("\nDescriptive two-point model: attention_us=%.4f+%.6f*end; other_us=%.4f\n", base, slope, outside)
	fmt.Printf("attention=wait at %.2f; attention=other at %.2f. Intermediate lengths unmeasured on Pi.\n", (short["wait"]-base)/slope, (outside-base)/slope)
	fmt.Println("end estimated_ms estimated_tokens_per_second estimated_attention_percent")
	for _, t := range []float64{10, 64, 128, 192, 256, 512, 1024, 1536, 2044} {
		a := base + t*slope
		fmt.Printf("%.0f %.3f %.4f %.2f\n", t, (a+outside)/1e3, 1e6/(a+outside), 100*a/(a+outside))
	}

	// Exploratory model A(n,t) = f + b*n + c*t + d*(n*t-n*(n-1)/2).
	// With n=1, a=f+b and slope=c+d. Subtract A(1,t) and divide by n-1
	// to identify b+d*(t-n/2) from n=7 at t=7 and n=6 at t=2041.
	u := (start["attention"] - base - 7*slope) / 6
	v := (edit["attention"] - base - 2041*slope) / 5
	d := (v - u) / (2038 - 3.5)
	b := u - 3.5*d
	f := base - b
	c := slope - d
	rows := 0.
	for pos := 0; pos < 2047; pos += 16 {
		rows += float64(min(pos+16, 2047))
	}
	predict := 128*f + 2047*b + rows*c + (2047*1024)*d
	fmt.Printf("\nExploratory fit (us). fixed=%.3f appended=%.3f shared_per_row=%.3f per_causal_pair=%.3f\n", f, b, c, d)
	fmt.Printf("cold predicted=%.3f observed=%.3f residual=%.3f%%. Shared portion of slope=%.2f%% (not pure unpack).\n", predict/1e3, pre["attention"]/1e3, 100*(predict/pre["attention"]-1), 100*c/slope)
	// Sensitivity: replace the n=6 fit point with the entire cold sweep.
	d2 := (pre["attention"] - 128*base - 1919*u - rows*slope) / (2047*1024 - rows - 1919*3.5)
	predictEdit := base + slope*2041 + 5*(u+(2038-3.5)*d2)
	fmt.Printf("using prefill instead of edit: shared=%.3f per_pair=%.3f shared_fraction=%.2f%% edit_error=%.3f%%\n", slope-d2, d2, 100*(1-d2/slope), 100*(predictEdit/edit["attention"]-1))
}
