package main

import "fmt"

// Width counters are nested inside the decode phases. The GPU is still
// working during the host callback. Never add its counters to CPU durations.
type counts [10]int64

func (c *counts) add(z counts) {
	for i, v := range z {
		c[i] += v
	}
}
func (c counts) emit(name string, width int, calls int64, key string) {
	if c[0] == 0 {
		return
	}
	check(c[1] <= c[2] && calls > 0, "bad GPU bounds")
	// Nominal 300 MHz times 12 QPUs. The aggregate execution and TMU
	// counter equivalents are descriptive, not exclusive saved wall time.
	row("qpu", name, width, key, calls, c[0], ms(c[1], calls), ms(c[2], calls), ms(c[3], 3600*calls),
		ms(c[4], 3600*calls), ms(c[5], 3600*calls), pct(c[3], 3600*c[2]), pct(c[4], 3600*c[2]), pct(c[5], 3600*c[2]), c[6], c[7], c[8], c[9])
}

func instrument() {
	row("qpu", "case", "width", "section", "calls", "jobs", "lo_ms_call", "hi_ms_call", "exec_eq_ms_call", "tmu_eq_ms_call", "idle_eq_ms_call", "exec_pct_hi", "tmu_pct_hi", "idle_pct_hi", "i_miss", "uniform_miss", "l2_miss", "vdw_stall")
	row("arm", "case", "post_first", "decode_us", "ordinary_us", "submit_us", "during_us", "wait_us", "invalidate_us", "collect_us", "outside_us", "gpu_hi_us", "wait_pct", "br_samples", "branches", "mispredicted", "mispred_pct", "dependency_samples", "dep_cycles", "dep_stall", "dep_pct", "fetch_pct", "cache_samples", "cache_cycles", "arm_i_miss", "arm_d_miss", "polls")
	row("search", "case", "outputs", "head_us", "shortlist", "search_n", "full_rescan", "proj_us", "rank_us", "gather_us", "tail_us", "unattributed_us")
	for _, name := range []string{"fast", "read2"} {
		ref := board(current+name+"-pair", 2)
		ts := board(current+"widths-"+name+"-pair", 2)
		for i, t := range ts {
			r, b := match(ref[i], t, false)
			check(r == len(t.tokens) && b == r && t.need("proposed") == ref[i].need("proposed") && t.need("verified") == ref[i].need("verified"), "profiling changed outputs")
		}
		m, _, d := fold(ts)
		_, _, ctrl := fold(ref)
		n := m["outputs"]
		calls := n - m["verified"]
		two := m["proposed"]
		var all counts
		for w, nb := range []int64{calls - two, two} {
			var main, tail, total counts
			for slot, key := range []string{"q1", "qkv+o", "out", "gate", "up", "down", "o+misc", "down-end", "gate-end", "up-end", "both-end", "twin"} {
				var v counts
				prefix := fmt.Sprintf("w%d_%d_", w, slot)
				if _, ok := m[prefix+"0"]; ok {
					for j := range v {
						v[j] = m.need(fmt.Sprint(prefix, j))
					}
				}
				v.emit(name, w+1, nb, key)
				if slot >= 3 && slot <= 5 {
					check(v[0] == 24*nb, "expected 24 main jobs/call")
					main.add(v)
				}
				if slot >= 7 {
					tail.add(v)
				}
				// ff.rs::tails submits the combined suffix with hal_q_cross.
				// It updates WIDTHS[10] only, outside gpu_op / COUNTS.
				if slot != 10 {
					all.add(v)
				} else {
					check(v[0] == 24*nb, "wrong paired suffix count")
				}
				total.add(v)
			}
			main.emit(name, w+1, nb, "ffn-main")
			tail.emit(name, w+1, nb, "ffn-ends")
			total.emit(name, w+1, nb, "all")

		}
		for i, k := range []string{"jobs", "", "gpu_us", "cycles", "stall", "q_idle", "ic_miss", "uc_miss", "l2miss", "vdw_stall"} {
			if k != "" {
				check(all[i] == m.need(k), "%s count mismatch %d vs %d", k, all[i], m[k])
			}
		}
		check(m.need("br_n")+m.need("dep_n")+m.need("cache_n") == n, "ARM event coverage mismatch")
		left := d["all"]
		for _, k := range []string{"submit", "during", "wait", "invalidate", "collect"} {
			left -= m.need(k)
		}
		check(left >= 0, "overlapping ARM timing")
		row("arm", name, n, d["all"], ctrl["all"], m["submit"], m["during"], m["wait"], m["invalidate"], m["collect"], left, m["gpu_us"], pct(m["wait"], d["all"]),
			m["br_n"], m.need("branches"), m.need("br_miss"), pct(m["br_miss"], m["branches"]), m["dep_n"], m.need("dep_cycles"), m.need("dep_stall"), pct(m["dep_stall"], m["dep_cycles"]), pct(m.need("ifetch_stall"), m["dep_cycles"]), m["cache_n"], m.need("cache_cycles"), m.need("arm_i_miss"), m.need("arm_d_miss"), m.need("polls"))
	}
	for _, name := range []string{"trio", "read2", "trio-512"} {
		var ts []trace
		if name == "trio-512" {
			ts = board(previous+name, 1)
		} else {
			ts = five(name)
		}
		m, _, d := fold(ts)
		left := d["head"]
		for _, k := range []string{"proj", "rank", "gather", "tail"} {
			left -= m.need("search_" + k + "_us")
		}
		check(left >= 0, "search timings exceed head time")
		row("search", name, m["outputs"], d["head"], m["shortlist"], m["search_n"], m["full_rescan"], m["search_proj_us"], m["search_rank_us"], m["search_gather_us"], m["search_tail_us"], left)
	}
}
