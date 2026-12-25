package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"strings"
)

type work struct{ instructions, add, mul, dual, repacked, dot, tmu, fpadd, fpmul int64 }

func issues(path string) map[int]work {
	f, e := os.Open(path)
	if e != nil {
		panic(e)
	}
	defer f.Close()
	csvr := csv.NewReader(f)
	csvr.Comma = '\t'
	headers, e := csvr.Read()
	if e != nil {
		panic(e)
	}
	all := map[int]work{}
	seen := map[string]bool{}
	for {
		cells, err := csvr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			panic(err)
		}
		v := map[string]string{}
		for i, col := range headers {
			v[col] = cells[i]
		}
		get := func(k string) int64 { return number(v[k], 10) }
		n, jobs := get("positions"), get("jobs_call")
		w := all[int(n)]
		id := v["positions"] + "-" + v["part"]
		check(!seen[id] && jobs > 0, "bad instruction coverage %s", id)
		seen[id] = true
		check(n > 2 || v["counter_delta_pct"] == "0.000000", "unmatched execution counts")
		w.instructions += jobs * get("steps_job")
		w.add += jobs * get("add")
		w.mul += jobs * get("mul")
		w.dual += jobs * get("dual")
		w.fpadd += jobs * get("fp_addsub")
		w.fpmul += jobs * get("fp_mul")
		w.repacked += jobs * max(get("add"), get("mul"))
		w.dot += jobs * get("rows") * get("cols") * n / 192
		w.tmu += jobs * get("tmu")
		all[int(n)] = w
	}
	row("dispatch", "positions", "steps_per_qpu", "add_pct", "mul_pct", "dual_pct", "fp_addsub_pct", "fp_mul_pct", "tmureads", "ideal_alu_steps", "ideal_dot_steps", "issued_ms_per_position_equiv")
	for _, n := range []int{1, 2, 4, 6, 8, 12, 16} {
		w := all[n]
		for _, part := range []string{"gate", "up", "down"} {
			check(seen[fmt.Sprintf("%d-%s", n, part)], "missing section")
		}
		check(w.dot == int64((2*4608*896+768*4864)*24/192*n) && w.dot <= w.repacked && w.repacked <= w.instructions, "bad dimensions")
		percent := func(k int64) float64 { return pct(k, w.instructions) }
		row("dispatch", n, w.instructions, percent(w.add), percent(w.mul), percent(w.dual), percent(w.fpadd), percent(w.fpmul), w.tmu, w.repacked, w.dot, ms(w.instructions, 75*int64(n)))
	}
	return all
}

func preWork(m map[int]work, n int) (int64, string) {
	var total int64
	var shape []string
	for n > 0 {
		next := min(n, 16)
		_, pad := layout(next)
		steps := m[next+pad].instructions
		check(steps > 0, "missing prefill work")
		total += steps
		shape = append(shape, fmt.Sprint(next+pad))
		n -= next
	}
	return total, strings.Join(shape, "+")
}

func sensitivity(path string, sim, ts []trace) {
	w := issues(path)
	m, _, d := fold(ts)
	var packed, dot, issued int64
	for i, c := range []int64{m["outputs"] - m["verified"] - m["proposed"], m["proposed"]} {
		z := w[i+1]
		packed += z.repacked * c
		dot += z.dot * c
		issued += z.instructions * c
	}
	// Four clocks per instruction at 300 MHz, per worker. Do not
	// multiply by 12 again when converting one worker's steps to time.
	for _, target := range []struct {
		key   string
		steps int64
	}{{"fixed_ops", packed}, {"dense_dot_only", dot}} {
		save := float64(issued-target.steps) / 75
		row("budget", "ffn_main_issue", target.key, 0, save/1000/float64(m["outputs"]), 1e6*float64(m["outputs"])/(float64(d["all"])-save), 1e6*float64(m["tokens"])/(float64(m["total_us"])-save), 100*save/float64(m["total_us"]))
	}
	row("prefill_work", "case", "query", "inputs", "reused", "fresh_widths", "reuse_widths", "fresh_main_steps", "reuse_main_steps", "reduction_pct")
	for _, set := range []struct {
		name string
		data []trace
	}{{"read2", ts}, {"trio-cross", board(previous+"trio-cross", 12)}, {"qemu", sim}} {
		if len(set.data) == 0 {
			continue
		}
		var last []int64
		var orig, after int64
		var count, reused int
		for i, t := range set.data {
			n, p := len(t.input), common(last, t.input)
			a, s := preWork(w, n)
			b, r := preWork(w, n-p)
			row("prefill_work", set.name, i+1, n, p, s, r, a, b, pct(a-b, a))
			orig += a
			after += b
			count += n
			reused += p
			last = t.input
		}
		row("prefill_work", set.name, "all", count, reused, "-", "-", orig, after, pct(orig-after, orig))
	}
}
