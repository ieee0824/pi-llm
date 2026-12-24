package main

import (
	"fmt"
	"math"
	"slices"
)

// Each measurement in mode 2 times one of the eight groups per position.
// The K/V estimates are contained in qk and pv. Use group totals from mode
// 1, scaling only by mode 2's sampled proportions. Report the calibration
// and instrumentation costs separately, including out-of-range estimates.
func layer(path string) {
	var rows []record
	var cal float64
	var calibrated, done, icount bool
	scan(path, func(w []string) {
		if done {
			return
		}
		switch w[0] {
		case "ICOUNT":
			require(parse(w[1:])["virtual_ns_per_instruction"] == 16, "unexpected virtual clock")
			icount = true
		case "KVCAL":
			m := parse(w[1:])
			require(!calibrated && m["pairs"] == 8192, "missing calibration")
			cal = m["us"] / m["pairs"]
			calibrated = true
		case "KVPROBE":
			require(calibrated, "missing calibration")
			m := parse(w[1:])
			_ = m.sum("n end rep mode us put zero poll qk sm pv kget vget crc")
			require(m["us"] > 0 && m["us"] >= m.sum("put zero poll qk sm pv") && m["kget"] <= m["qk"] && m["vget"] <= m["pv"], "bad timings %v", m)
			rows = append(rows, m)
		case "[done]":
			done = true
		}
	})
	require(done && len(rows) == 162, "expected 162 rows, got %d", len(rows))
	if icount {
		fmt.Println("# ICOUNT 16 virtual ns per ARM instruction. All us are virtual. Not hardware time.")
	}
	fmt.Printf("# empty clock pair %.6f us. End and n are token counts. Layers=1. Times in us.\n", cal)
	fmt.Println("end n ctrl_min ctrl_med ctrl_max coarse_min coarse_med coarse_max sampled_min sampled_med sampled_max coarse_pct sampled_pct put zero poll qk soft pv k_est v_est decode_pct decode_lo_pct decode_hi_pct dots_weighted_pct crc flag")
	for _, end := range []int{16, 64, 128, 192, 256, 512, 1024, 1536, 2047} {
		for _, n := range []int{1, 16} {
			var modes [3][]record
			crc := rows[0]["crc"]
			for i, r := range rows[:9] {
				mode := (i/3 + i%3) % 3
				require(int(r["n"]) == n && int(r["end"]) == end && int(r["rep"]) == i/3 && int(r["mode"]) == mode && r["crc"] == crc, "unexpected trial or differing output: %v", r)
				modes[mode] = append(modes[mode], r)
			}
			rows = rows[9:]
			fmt.Printf("%d %d", end, n)
			for _, g := range modes {
				t := values(g, "us")
				fmt.Printf(" %.0f %.0f %.0f", t[0], t[1], t[2])
			}
			u, c, d := median(modes[0], "us"), median(modes[1], "us"), median(modes[2], "us")
			fmt.Printf(" %.2f %.2f", 100*(c/u-1), 100*(d/u-1))
			phase := record{}
			for _, k := range []string{"put", "zero", "poll", "qk", "sm", "pv"} {
				phase[k] = median(modes[1], k)
				fmt.Printf(" %.0f", phase[k])
			}
			flag := ""
			if c/u > 1.1 || c/u < .9 {
				flag = "coarse"
			}
			if d/u > 1.1 || d/u < .9 {
				flag += "sampled"
			}
			var k, v, both []float64
			noisy := false
			for _, r := range modes[2] {
				corrected := func(part, total string) float64 {
					frac := 8 * (r[part] - float64(end)*cal) / r[total]
					if frac < 0 || frac > 1 {
						noisy = true
					}
					return frac * phase[total]
				}
				kt, vt := corrected("kget", "qk"), corrected("vget", "pv")
				k = append(k, kt)
				v = append(v, vt)
				both = append(both, (kt+vt)*100/c)
			}
			slices.Sort(k)
			slices.Sort(v)
			slices.Sort(both)
			if noisy {
				flag += "noise"
			}
			if flag == "" {
				flag = "ok"
			}
			fmt.Printf(" %.1f %.1f %.2f %.2f %.2f %.2f %.0f %s\n", k[1], v[1], both[1], both[0], both[2], 100*(phase["qk"]+phase["pv"])/c-both[1], crc, flag)
		}
	}
}

// Match IDs and score bits, not only decoded text. Compare wall-clock
// components one at a time because the projection counters are inclusive.
func compare(q, base []query) {
	require(len(q) == 10 && len(q) == len(base), "incomplete sweep")
	fmt.Println("QEMU F, CPU only. All time columns in ms per prediction.")
	fmt.Println("input reused stage n mean_end control probe difference_pct attention put zero poll qk soft pv attn_rest linear q k v o gate_proj up down head activation other flag")
	total, skipped, large := 0, 0, 0
	for i, t := range q {
		b := base[i]
		require(t.mode == "F" && b.mode == "F" && t.reused == b.reused && slices.Equal(t.input, b.input) && slices.Equal(t.tokens, b.tokens), "different inputs, reuse, ID or score on request %d", i+1)
		require(len(t.input) == []int{7, 8, 15, 63, 127, 191, 255, 511, 8, 7}[i] && t.reused == []int{0, 0, 0, 13, 61, 125, 189, 253, 0, 0}[i], "unexpected input or reuse pattern")
		require(len(t.rows) == []int{6, 6, 4, 4, 4, 4, 4, 4, 6, 6}[i], "unexpected output length")
		total += len(t.rows)
		if t.skew() > .01 || b.skew() > .01 {
			fmt.Printf("excluded request=%d input=%d control_clock_skew=%.4f%% probe_clock_skew=%.4f%%\n", i+1, len(t.input), 100*b.skew(), 100*t.skew())
			skipped++
			continue
		}
		show := func(stage string, rs, ctrl []record) {
			p, c := avg(rs), avg(ctrl)
			fmt.Printf("%d %d %s %d %.0f %.3f %.3f %.2f", len(t.input), t.reused, stage, len(rs), p["end"], c["elapsed"]/1000, p["elapsed"]/1000, 100*(p["elapsed"]/c["elapsed"]-1))
			for _, k := range []string{"attention", "kv_put", "kv_zero", "kv_poll", "kv_qk", "kv_soft", "kv_pv", "kv_rest", "linear", "proj_q", "proj_k", "proj_v", "proj_o", "proj_gate", "proj_up", "proj_down", "proj_head", "gate"} {
				fmt.Printf(" %.3f", p.sum(k)/1000)
			}
			flag := "ok"
			if math.Abs(p["elapsed"]/c["elapsed"]-1) > .10 {
				flag = "over10"
				large++
			}
			fmt.Printf(" %.3f %s\n", (p["elapsed"]-p.sum("linear attention gate"))/1000, flag)
		}
		show("first", t.rows[:1], b.rows[:1])
		if len(t.rows) > 1 {
			show("decode", t.rows[1:], b.rows[1:])
		}
	}
	require(slices.Equal(q[0].tokens, q[9].tokens) && slices.Equal(q[1].tokens, q[8].tokens), "before/after drift")
	fmt.Printf("matched %d selected IDs, runner-up IDs and both scores bitwise across %d requests.\n", total, len(q))
	fmt.Printf("excluded %d request pairs for clock skew; %d phase differences over 10%%.\n", skipped, large)
}
