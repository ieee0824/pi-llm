package main

import (
	"fmt"
	"slices"
)

// The firmware reports how many proposals were accepted. In these physical
// runs the second token of an accepted pair is sent within 1 ms. This is a
// checkable property of these traces, not a definition of speculative decode.
type group struct {
	from, to int
	us       int64
}

func intervals(t trace) (g []group, dt []int64) {
	check(!t.simulation, "QEMU cadence is not board cadence")
	hits := int64(0)
	for i := 1; i < len(t.tokens); i++ {
		d := t.tokens[i].at - t.tokens[i-1].at
		dt = append(dt, d)
		if d < 1000 {
			check(d > 0 && len(g) > 0 && g[len(g)-1].from == i, "unpaired sub-ms interval")
			g[len(g)-1].to++
			g[len(g)-1].us += d
			hits++
		} else {
			g = append(g, group{i + 1, i + 1, d})
		}
	}
	check(hits == t.need("verified"), "inferred %d pairs, logged %d", hits, t.need("verified"))
	check(sum(dt) == t.need("decode_us"), "incomplete time range")
	return
}

func sum(xs []int64) (n int64) {
	for _, v := range xs {
		n += v
	}
	return
}
func distribution(name, key string, x []int64) {
	if len(x) == 0 {
		return
	}
	slices.Sort(x)
	p := func(n int) int64 { return x[(len(x)*n-1)/100] }
	row("cadence", name, key, len(x), sum(x), x[0], p(50), p(95), p(99), p(100), ms(sum(x), int64(len(x))))
}

func cadence(name string, ts []trace) {
	var all, each, other, pairs, burst []int64
	for _, t := range ts {
		g, dt := intervals(t)
		all = append(all, dt...)
		for _, a := range g {
			each = append(each, a.us)
			if a.to != a.from {
				pairs = append(pairs, a.us)
				burst = append(burst, dt[a.to-2])
			} else {
				other = append(other, a.us)
			}
		}
	}
	check(sum(each) == sum(all), "time dropped while merging")
	distribution(name, "per_token", all)
	distribution(name, "per_call", each)
	distribution(name, "non_pair", other)
	distribution(name, "pair", pairs)
	distribution(name, "second_interval", burst)
}

func windows(name string, t trace) {
	g, _ := intervals(t)
	for lo := 1; lo <= len(t.tokens); lo += 64 {
		hi := min(lo+63, len(t.tokens))
		var single, paired []int64
		from, end := 0, 0
		for _, r := range g {
			if r.from < lo || r.from > hi {
				continue
			}
			if from == 0 {
				from = r.from
			}
			end = r.to
			if r.from == r.to {
				single = append(single, r.us)
			} else {
				paired = append(paired, r.us)
			}
		}
		n := int64(len(single) + 2*len(paired))
		calls := int64(len(single) + len(paired))
		us := sum(single) + sum(paired)
		check(int(n) == end-from+1 && us == t.tokens[end-1].at-t.tokens[from-2].at, "broken window")
		row("windows", name, from, end, n, calls, len(paired), us, rate(n, us), ms(us, calls), ms(sum(single), int64(len(single))), ms(sum(paired), int64(len(paired))))
	}
}

func halves(name string, a, b trace) {
	next, bits := match(a, b, true)
	check(next == 256 && bits == 256, "long prefix scores differ")
	before := phase(a, "d")
	total := phase(b, "d")
	g, _ := intervals(b)
	mid := b.tokens[255].at - b.tokens[0].at
	var accepted int64
	for _, p := range g {
		check(!(p.from == 256 && p.to == 257), "pair crosses half boundary")
		if p.to <= 256 && p.from != p.to {
			accepted++
		}
	}
	check(a.need("verified") == accepted, "prefix acceptance mismatch")
	fmt.Printf("%s: identical prefix, observed time to 256 minus separate trace = %+d us\n", name, mid-before["all"])
	for part := 0; part < 2; part++ {
		get := func(k string) int64 {
			if part == 0 {
				return a.need(k)
			}
			return b.need(k) - a.need(k)
		}
		z := func(k string) int64 {
			if part == 0 {
				return before[k]
			}
			return total[k] - before[k]
		}
		elapsed := mid
		if part == 1 {
			elapsed = total["all"] - mid
		}
		n := int64(255 + part)
		calls := n - get("verified")
		row("halves", name, part+1, n, calls, get("proposed"), get("verified"), get("full_rescan"), elapsed, rate(n, elapsed), ms(elapsed, n), ms(elapsed, calls), z("all"), ms(z("attn"), n), ms(z("attn"), calls), ms(z("ffn"), n), ms(z("ffn"), calls), ms(z("head"), n), ms(z("attn_block"), n), ms(z("all")-z("attn")-z("ffn")-z("head"), n))
	}
}

func longRuns(best []trace) {
	row("cadence", "case", "kind", "n", "sum_us", "min_us", "p50_us", "p95_us", "p99_us", "max_us", "mean_ms")
	row("windows", "case", "from", "to", "outputs", "calls", "pairs", "us", "tok_s", "ms_call", "ms_other", "ms_pair")
	row("halves", "case", "half", "outputs", "calls", "proposed_est", "verified", "rescans_est", "actual_us", "tok_s", "ms_token", "ms_call", "phase_total_est_us", "attn_ms_token", "attn_ms_call", "ffn_ms_token", "ffn_ms_call", "head_ms_token", "attn_block_ms_token", "rest_except_attn_ffn_head_ms_token")
	cadence("read2", best)
	for i, t := range best {
		cadence("read2-"+prompts[i], []trace{t})
	}
	anchor := board(current+"trio-long", 1)[0]
	for _, key := range []string{"trio", "tight", "fast"} {
		ts := board(current+key+"-long", 1)
		match(anchor, ts[0], false)
		parts(key+"-256", ts)
		cadence(key+"-256", ts)
		windows(key+"-256", ts[0])
	}
	full := board(previous+"trio-512", 1)
	parts("trio-512", full)
	cadence("trio-512", full)
	windows("trio-512", full[0])
	halves("trio", anchor, full[0])
	repA, repB := board(previous+"triocheck-long", 1)[0], board(previous+"triocheck-512", 1)[0]
	match(anchor, repA, false)
	match(full[0], repB, false)
	halves("triocheck", repA, repB)
}

func prices() {
	row("prices", "class", "calls", "outputs", "us", "ms_call", "ms_output", "pct_decode")
	ts := five("prices")
	ref := five("fast")
	var measured int64
	for i, t := range ts {
		match(ref[i], t, false)
		g, _ := intervals(t)
		for _, p := range g {
			if p.to > p.from {
				measured += p.us
			}
		}
	}
	m, _, _ := fold(ts)
	n := m["outputs"]
	hit := m["verified"]
	miss := m["proposed"] - hit
	one := n - hit - m["proposed"]
	var total int64
	for i, k := range []string{"one", "miss", "pair"} {
		calls := []int64{one, miss, hit}[i]
		tokens := calls
		if i == 2 {
			tokens *= 2
		}
		us := m.need(k + "_us")
		row("prices", k, calls, tokens, us, ms(us, calls), ms(us, tokens), pct(us, m["decode_us"]))
		total += us
	}
	check(total == m["decode_us"] && measured == m["pair_us"], "price timing off by %d us (pairs %+d)", m["decode_us"]-total, measured-m["pair_us"])
}
