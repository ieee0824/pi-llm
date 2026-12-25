// Read archived Pi counts and new VC4 traces. The what-if calculations
// below are not measurements or a simulator of memory latency.
package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	layers      = 24
	issuesPerMS = 75000. // 300 MHz, four cycles per 16-lane instruction
	target      = 1000. / 15
)

type fields map[string]string

func require(b bool, msg string) {
	if !b {
		panic(msg)
	}
}
func must(err error) {
	if err != nil {
		panic(err)
	}
}
func (f fields) i(key string) int { v, e := strconv.Atoi(f[key]); must(e); return v }
func (f fields) f(key string) float64 {
	v, e := strconv.ParseFloat(f[key], 64)
	must(e)
	require(!math.IsNaN(v) && !math.IsInf(v, 0), key)
	return v
}
func rows(name string) []fields {
	f, err := os.Open(name)
	must(err)
	defer f.Close()
	r := csv.NewReader(f)
	r.Comma = '\t'
	header, err := r.Read()
	must(err)
	var out []fields
	for {
		v, e := r.Read()
		if e == io.EOF {
			break
		}
		must(e)
		rec := fields{}
		for j, h := range header {
			rec[h] = v[j]
		}
		out = append(out, rec)
	}
	return out
}

type counts struct{ single, pair, confirmed, tokens, us int }

func (c counts) project(x, y float64) float64 {
	return (float64(c.single)*x + float64(c.pair)*y) / float64(c.tokens)
}
func (c counts) measuredMS() float64 { return float64(c.us) / 1e3 / float64(c.tokens) }

type instruction struct{ steps, unif, tmu, rewind, bytes int }
type program struct {
	name       string
	one, two   instruction
	endSavings int // reduction of the width-2 critical path across 24 layers
	extraBytes int // additional width-2 tail loads and stores
}
type record struct {
	requests []string
	timings  map[string]counts
	code     map[string]instruction
	old      program
	stall    [2]float64
	upper    [2]float64
	ffnUS    int
}

func load(base, prev string, files []string) record {
	r := record{timings: map[string]counts{}, code: map[string]instruction{}}
	var sum counts
	for _, f := range rows(filepath.Join(prev, "timing.tsv")) {
		name := f["case"]
		if name != "read2" && !strings.HasPrefix(name, "read2-") {
			continue
		}
		c := counts{f.i("calls") - f.i("proposed"), f.i("proposed"), f.i("verified"), f.i("post_first"), f.i("decode_us")}
		require(c.single >= 0 && c.pair >= c.confirmed && c.confirmed >= 0 && c.single+c.pair+c.confirmed == c.tokens && c.us > 0 && f.i("tokens")-f.i("runs") == c.tokens, "invalid pairing "+name)
		require(r.timings[name].tokens == 0, "duplicate "+name)
		r.requests = append(r.requests, name)
		r.timings[name] = c
		if name != "read2" {
			sum.single += c.single
			sum.pair += c.pair
			sum.confirmed += c.confirmed
			sum.tokens += c.tokens
			sum.us += c.us
		}
	}
	require(len(r.requests) == 6 && sum == r.timings["read2"], "aggregate")
	for _, f := range rows(filepath.Join(prev, "stages.tsv")) {
		if f["case"] == "read2" && f["part"] == "decode" && f["stage"] == "ffn" {
			r.ffnUS = f.i("us")
		}
	}
	require(r.ffnUS > 0 && r.ffnUS < sum.us, "invalid stage time")
	for _, f := range rows(filepath.Join(prev, "qpu.tsv")) {
		if f["case"] == "read2" && f["section"] == "ffn-main" {
			r.stall[f.i("width")-1] = f.f("tmu_eq_ms_call")
			r.upper[f.i("width")-1] = f.f("hi_ms_call")
		}
	}
	require(r.stall[0] > 0 && r.stall[1] > 0, "missing TMU count")
	for _, file := range files {
		seen := map[string]map[string]bool{}
		temp := map[string]instruction{}
		for _, f := range rows(filepath.Join(base, file)) {
			name := f["program"]
			if strings.HasSuffix(name, "_arm_rne") {
				continue
			}
			op := f["op"]
			n := f.i("width")
			require((n == 1 || n == 2) && strings.HasSuffix(name, strconv.Itoa(n)), name)
			m, k := 4608, 896
			if op == "down" {
				m, k = 768, 4864
			} else {
				require(op == "gate" || op == "up", op)
			}
			require(f.i("rows") == m && f.i("cols") == k && f.i("outputs") == m*layers*n && f.i("bit_mismatches") == 0, "not exact/full: "+name+"/"+op)
			require(f.i("tmu") == m/192*k/32*5, "traffic "+op)
			if seen[name] == nil {
				seen[name] = map[string]bool{}
			}
			require(!seen[name][op], "duplicate op "+op)
			seen[name][op] = true
			v := temp[name]
			v.steps += layers * f.i("steps_job")
			v.unif += layers * f.i("uniforms")
			v.tmu += layers * f.i("tmu")
			v.rewind += layers * f.i("rewinds")
			require(v.bytes == 0 || v.bytes == f.i("code_bytes"), "size "+name)
			v.bytes = f.i("code_bytes")
			temp[name] = v
		}
		for name, v := range temp {
			require(len(seen[name]) == 3, "missing op "+name)
			old, ok := r.code[name]
			require(!ok || old == v, "different records "+name)
			r.code[name] = v
		}
	}
	r.old = r.variant("read2", "flow1", "issue2")
	for _, f := range rows(filepath.Join(prev, "dispatch.tsv")) {
		n := f.i("positions")
		if n > 2 {
			continue
		}
		old := []instruction{r.old.one, r.old.two}[n-1]
		require(f.i("steps_per_qpu") == old.steps && f.i("tmureads") == old.tmu, "baseline mismatch")
	}
	return r
}
func (r record) variant(name, one, two string) program {
	a, b := r.code[one], r.code[two]
	require(a.steps > 0 && b.steps > 0 && a.tmu == b.tmu, "program "+name)
	return program{name: name, one: a, two: b}
}
func (r record) delta(c counts, p program) float64 {
	return c.project(float64(r.old.one.steps-p.one.steps), float64(r.old.two.steps-p.two.steps+p.endSavings)) / issuesPerMS
}
func (r record) write(w io.Writer, variants []program, details bool) {
	if details {
		fmt.Fprintln(w, "program\tcase\tpost_first\twidth1\twidth2\tverified\tmeasured_ms_tok\tmeasured_tok_s\ttail_saving_ms_tok\tadditional_tail_MB_pair\tissue_saving_ms_tok\told_main_tmu_eq_ms_tok\tif_same_wait_tok_s\tif_half_wait_tok_s\tif_zero_wait_tok_s\tremaining_ms_after_zero_wait")
	} else {
		fmt.Fprintln(w, "program\twidth\tbytes\tissues_per_qpu_call\tissue_reduction_pct\tissue_ms_call\ttmu_requests\tuniforms\trewinds\textra_uniform_MB_all_qpus\tbreak_even_issue_per_extra_uniform\ttail_saving_ms_tok\tadditional_tail_MB_pair\tissue_saving_ms_tok\tif_same_wait_tok_s\tremaining_ms_tok")
	}
	for _, p := range variants {
		c := r.timings["read2"]
		d := r.delta(c, p)
		if !details {
			for i, v := range []instruction{p.one, p.two} {
				old := []instruction{r.old.one, r.old.two}[i]
				saved, extra := float64(old.steps-v.steps), float64(v.unif-old.unif)
				rate := "-"
				if extra > 0 {
					rate = fmt.Sprintf("%.6f", saved/extra)
				}
				fmt.Fprintf(w, "%s\t%d\t%d\t%d\t%.5f\t%.5f\t%d\t%d\t%d\t%.5f\t%s\t%.5f\t%.5f\t%.5f\t%.5f\t%.5f\n",
					p.name, i+1, v.bytes, v.steps, saved*100/float64(old.steps), float64(v.steps)/issuesPerMS, v.tmu, v.unif, v.rewind, extra*12*4/1e6, rate, c.project(0, float64(p.endSavings))/issuesPerMS, float64(p.extraBytes)/1e6, d, 1000/(c.measuredMS()-d), c.measuredMS()-d-target)
			}
			continue
		}
		for _, name := range r.requests {
			c = r.timings[name]
			saved := r.delta(c, p)
			old := c.measuredMS()
			stall := c.project(r.stall[0], r.stall[1])
			b := old - saved
			fmt.Fprintf(w, "%s\t%s\t%d\t%d\t%d\t%d\t%.5f\t%.5f\t%.5f\t%.5f\t%.5f\t%.5f\t%.5f\t%.5f\t%.5f\t%.5f\n",
				p.name, name, c.tokens, c.single, c.pair, c.confirmed, old, 1000/old, c.project(0, float64(p.endSavings))/issuesPerMS, float64(p.extraBytes)/1e6, saved, stall, 1000/b, 1000/(b-stall/2), 1000/(b-stall), b-stall-target)
		}
	}
}
func main() {
	base := flag.String("root", "experiments/2026-12-25-qwen-ffn-redesign", "experiment directory")
	prev := flag.String("prev", "experiments/2026-12-25-qwen-end-to-end/results", "archived real device analysis")
	details := flag.Bool("scenarios", false, "per prompt and hypothetical stall changes")
	traffic := flag.Bool("traffic", false, "sensitivity to a cap on read throughput")
	files := flag.String("data", sources, "full instruction trace tables under root")
	extra := flag.String("more", "", "additional program stems (comma separated)")
	ceiling := flag.Bool("ceiling", false, "octave issue and read sensitivity on the fixed five development inputs")
	prices := flag.String("prices", "", "directory with pricing-enabled pair and prior logs")
	oracle := flag.String("oracle", "", "optimistic proposal coverage on development pricing logs only")
	span := flag.Bool("span", false, "issue/read sensitivity of the release candidate")
	choose := flag.Bool("choose-widths", false, "optimistic fastest observed panel for each input width")
	flag.Parse()
	if *choose {
		writeChoice(os.Stdout, *base)
		return
	}
	if *span {
		writeModel(os.Stdout, spanProfile(*base))
		return
	}
	if *oracle != "" {
		writeOracle(os.Stdout, *oracle)
		return
	}
	if *prices != "" {
		writePrices(os.Stdout, *prices)
		return
	}
	if *ceiling {
		writeCeiling(os.Stdout, *base)
		return
	}
	r := load(*base, *prev, strings.Split(*files, ","))
	variants := []program{r.old, r.variant("row", "row1", "row2"), r.variant("line", "line1", "line2"), r.variant("run", "run1", "run2"),
		r.variant("cont-single", "cont1", "issue2"), r.variant("cont-pair", "flow1", "cont2"), r.variant("cont", "cont1", "cont2")}
	if *files == sources {
		for _, s := range []string{"hoist", "even", "ring6", "ring8"} {
			variants = append(variants, r.variant(s, s+"1", s+"2"))
		}
		variants = append(variants, r.variant("mixed", "ring81", "ring62"), r.variant("byte", "byte1", "byte2"), r.variant("ahead", "ahead1", "byte2"))
		variants = append(variants, r.ends(*base)...)
	}
	for _, name := range strings.Split(*extra, ",") {
		if name != "" {
			variants = append(variants, r.variant(name, name+"1", name+"2"))
		}
	}
	if *traffic {
		r.traffic(os.Stdout, variants)
		return
	}
	r.write(os.Stdout, variants, *details)
}
