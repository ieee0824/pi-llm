package main

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

const firstQwen = "experiments/2026-12-24-qwen-coder-zero/"

func setup(name, path string) {
	f, e := os.Open(path)
	if e != nil {
		panic(e)
	}
	defer f.Close()
	var kernel, model, ku, mu, total int64
	var kept, valid bool
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		l := scan.Text()
		if l == "model reused, 0 bytes sent" {
			kept = true
		}
		if strings.HasPrefix(l, "source=ram ") {
			valid = strings.Contains(l, "model_bytes=309012032 model_crc=be34a60c valid=true")
		}
		if strings.HasPrefix(l, "update_total_us=") {
			total = number(strings.TrimPrefix(l, "update_total_us="), 10)
			break
		}
		p := strings.Fields(l)
		if len(p) < 7 || (p[0] != "kernel" && p[0] != "model") || p[2] != "100.00%" {
			continue
		}
		raw := strings.TrimSuffix(strings.TrimPrefix(p[3], "elapsed="), "s")
		seconds, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			panic(err)
		}
		us := int64(1e6*seconds + 0.5)
		bytes := number(strings.TrimPrefix(p[6], "sent="), 10)
		if p[0] == "kernel" {
			kernel = bytes
			ku = us
		} else {
			model = bytes
			mu = us
		}
	}
	if scan.Err() != nil {
		panic(scan.Err())
	}
	check(valid && kernel > 0 && ku > 0 && ((kept && model == 0 && mu == 0) || (!kept && model == 309012032 && mu > 0)) && total > ku+mu, "bad update log")
	row("setup", name, kernel, model, ku, mu, total-ku-mu, total)
}

// Counterfactual, preserving all durations outside the selected stage.
// Overlapping rows (e.g. ffn versus ff and down) cannot be stacked.
func budget(ts []trace) {
	row("setup", "case", "kernel_bytes", "model_bytes", "kernel_us_approx", "model_us_approx", "other_us_approx", "update_us")
	setup("initial", firstQwen+"transfer.log")
	setup("read2", current+"read2-pair.log")
	row("budget", "target", "change", "first_saved_ms_per_answer", "decode_saved_ms_token", "new_decode_tok_s", "new_total_tok_s", "total_reduction_pct")
	m, p, d := fold(ts)
	evaluate := func(k, change string, pSaved, dSaved float64) {
		first, cont, total := float64(p["all"]), float64(d["all"]), float64(m["total_us"])
		check(pSaved <= first && dSaved < cont, "unrealistic timing budget")
		row("budget", k, change, pSaved/1e3/float64(m["responses"]), dSaved/1e3/float64(m["outputs"]), 1e6*float64(m["outputs"])/(cont-dSaved), 1e6*float64(m["tokens"])/(total-pSaved-dSaved), 100*(pSaved+dSaved)/total)
	}
	evaluate("baseline", "none", 0, 0)
	for _, k := range []string{"ff", "down", "ffn", "attn", "attn_block", "head", "misc", "gap"} {
		evaluate(k, "-20%", 0.2*float64(p[k]), 0.2*float64(d[k]))
	}
	evaluate("first", "-20%", 0.2*float64(p["all"]), 0)
	evaluate("decode", "-20%", 0, 0.2*float64(d["all"]))
	need := float64(d["all"]) - float64(m["outputs"])*1e6/15
	evaluate("decode", "15tok_s", 0, need)
	row("limits", "kind", "ms_token", "tok_s", "ffn_reduction_pct_for_15")
	var pairs, pairUS int64
	for _, t := range ts {
		g, _ := intervals(t)
		for _, a := range g {
			if a.from != a.to {
				pairs++
				pairUS += a.us
			}
		}
	}
	check(pairs == m["verified"], "bad pair substitution")
	row("limits", "all_successful_pairs_at_current_mean", ms(pairUS, 2*pairs), rate(2*pairs, pairUS), "-")
	row("limits", "15tok_s_gap", need/1e3/float64(m["outputs"]), 15, 100*need/float64(d["ffn"]))
	// Apply the observed cycle equivalents per true evaluation width (1 or 2)
	// to the five-prompt mix. This is an intentionally optimistic sensitivity.
	prof, _, _ := fold(board(current+"widths-read2-pair", 2))
	counts := func(m stats) []int64 { return []int64{m["outputs"] - m["verified"] - m["proposed"], m["proposed"]} }
	var us float64
	for i, n := range counts(m) {
		for _, s := range []string{"3", "4", "5"} {
			key := "w" + strconv.Itoa(i) + "_" + s + "_4"
			us += float64(prof.need(key)) * float64(n) / 3600 / float64(counts(prof)[i])
		}
	}
	evaluate("ffn_main_tmu", "optimistic_all", 0, us)
}
