// Run from the repository root. Analysis is offline. The board-only input
// list is explicit to avoid accidentally pooling benchmarks or opening holdouts.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	current  = "experiments/2026-12-25-qwen-15tps/"
	previous = "experiments/2026-12-25-qwen-10tps/"
)

var prompts = []string{"C", "Go", "Python", "Rust", "prose"}
var tables = map[string]*bytes.Buffer{}

func row(file string, vals ...any) {
	if tables[file] == nil {
		tables[file] = &bytes.Buffer{}
	}
	var p []string
	for _, v := range vals {
		if n, ok := v.(float64); ok {
			p = append(p, fmt.Sprintf("%.5f", n))
		} else {
			p = append(p, fmt.Sprint(v))
		}
	}
	fmt.Fprintln(tables[file], strings.Join(p, "\t"))
}
func publish(dir string) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		panic(err)
	}
	for f, b := range tables {
		if err := os.WriteFile(filepath.Join(dir, f+".tsv"), b.Bytes(), 0644); err != nil {
			panic(err)
		}
	}
}
func rate(n, us int64) float64 { return 1e6 * float64(n) / float64(us) }
func pct(n, d int64) float64   { return 100 * float64(n) / float64(d) }
func ms(us, n int64) float64   { return float64(us) / 1e3 / float64(n) }
func sec(us int64) float64     { return float64(us) / 1e6 }

func board(path string, n int) []trace {
	ts := read(path+".log", false)
	check(len(ts) == n, "%s: expected %d responses, got %d", path, n, len(ts))
	return ts
}
func five(k string) []trace {
	return append(board(current+k+"-pair", 2), board(current+k+"-prior", 3)...)
}
func fold(ts []trace) (m, p, d stats) {
	m, p, d = stats{}, stats{}, stats{}
	for _, t := range ts {
		check(!t.simulation, "simulator time in board aggregate")
		m.add(t.stats)
		p.add(phase(t, "p"))
		d.add(phase(t, "d"))
		m["inputs"] += int64(len(t.input))
		m["responses"]++
		m["outputs"] += int64(len(t.tokens) - 1)
	}
	return
}

func parts(name string, ts []trace) {
	m, p, d := fold(ts)
	count := m["responses"]
	n := m["outputs"]
	for _, s := range []struct {
		name  string
		time  stats
		units int64
	}{{"first", p, count}, {"decode", d, n}} {
		z := s.time
		for _, k := range slices.Concat(stages, []string{"gap", "ffn", "attn_block", "all"}) {
			row("stages", name, s.name, k, z[k], pct(z[k], z["all"]), ms(z[k], s.units))
		}
	}
	row("timing", name, count, m["inputs"], m["tokens"], m["eos"], n, m["first_us"], m["decode_us"], m["total_us"],
		m["wall_first_us"]-m["first_us"], m["wall_us"]-m["total_us"], pct(m["first_us"], m["total_us"]), rate(n, m["decode_us"]), rate(m["tokens"], m["total_us"]),
		m["proposed"], m["verified"], n-m["verified"], m["shortlist"], m["search_n"], m["full_rescan"])
}

func baseline(ts, ref []trace, name string) {
	check(len(ts) == len(ref), "missing reference")
	var firsts, temps []int64
	var rates []float64
	next, bits := 0, 0
	for i, t := range ts {
		check(t.prefix < 0, "prefill unexpectedly reused")
		r, b := match(ref[i], t, false)
		next += r
		bits += b
		firsts = append(firsts, t.need("first_us"))
		temps = append(temps, t.need("temp_mc"))
		rates = append(rates, rate(int64(len(t.tokens)-1), t.need("decode_us")))
		parts(name+"-"+prompts[i], []trace{t})
	}
	parts(name, ts)
	m, p, d := fold(ts)
	n := m["outputs"]
	fmt.Printf("%s ID=%d/%d next=%d bits=%d first %.4f s [%.4f,%.4f] decode %.4f [%.4f,%.4f] total %.4f s temp %.2f–%.2f\n", name, m["tokens"], m["tokens"], next, bits, sec(p["all"])/5, sec(slices.Min(firsts)), sec(slices.Max(firsts)), rate(n, d["all"]), slices.Min(rates), slices.Max(rates), sec(m["total_us"]), ms(slices.Min(temps), 1), ms(slices.Max(temps), 1))
}

func truncation(ts []trace) {
	row("horizon", "case", "through", "emitted", "first_us", "elapsed_us", "first_pct", "first_crossing_token")
	for _, limit := range []int{1, 8, 32, 0} {
		var first, elapsed, tokens int64
		for i, t := range ts {
			n := limit
			if n == 0 {
				n = len(t.tokens)
			}
			f := t.tokens[0].at
			crossing := ">" + fmt.Sprint(len(t.tokens))
			for j, tok := range t.tokens {
				if tok.at >= 2*f {
					crossing = fmt.Sprint(j + 1)
					break
				}
			}
			a := t.tokens[n-1].at
			row("horizon", prompts[i], limit, n, f, a, pct(f, a), crossing)
			first += f
			elapsed += a
			tokens += int64(n)
		}
		row("horizon", "all", limit, tokens, first, elapsed, pct(first, elapsed), "-")
	}
}

func main() {
	dir := flag.String("out", "build/qwen-end-to-end", "output directory")
	isa := flag.String("issue", "", "optional instruction trace summary from issue.sh")
	sim := flag.String("sim", "", "optional directory with fresh.log and reuse.log from prefix.sh")
	flag.Parse()
	analyze(*sim, *isa)
	publish(*dir)
}
func analyze(sim, isa string) {
	tables = map[string]*bytes.Buffer{}
	row("timing", "case", "runs", "input", "tokens", "eos", "post_first", "first_us", "decode_us", "total_us", "first_extra_us", "total_extra_us", "first_pct", "decode_tok_s", "total_tok_s", "proposed", "verified", "calls", "shortlist", "search_n", "rescan")
	row("stages", "case", "part", "stage", "us", "pct", "ms_per_answer_or_post_first_token")
	ref := five("trio")
	best := five("read2")
	for _, name := range []string{"trio", "tight", "fast", "read2"} {
		baseline(five(name), ref, name)
	}
	truncation(best)

	longRuns(best)
	prices()
	instrument()
	repeatability()
	var simTraces []trace
	if sim != "" {
		simTraces = simulated(sim)
		simset(filepath.Join(sim, "suffix"), "suffix", 2)
	}
	budget(best)
	if isa != "" {
		sensitivity(isa, simTraces, best)
	}
}
