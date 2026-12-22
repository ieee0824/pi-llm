// Recheck a complete USB transcript or the text recovered from SARAQPU.LOG.
// Run from the repository root. No device access or external libraries.
package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
)

const dir = "experiments/2026-12-22-sarashina-qpu/"
const zero = "experiments/2026-12-22-sarashina-zero/"

func need(ok bool, what string) {
	if !ok {
		panic(what)
	}
}
func checked[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
func num(s string) int64 {
	v := checked(strconv.ParseInt(s, 10, 64))
	need(v >= 0, "negative "+s)
	return v
}
func score(s string) float64 {
	v := float64(math.Float32frombits(uint32(checked(strconv.ParseUint(s, 16, 32)))))
	need(!math.IsNaN(v) && !math.IsInf(v, 0), "nonfinite score")
	return v
}
func read(name string) []string {
	return strings.Split(strings.ReplaceAll(string(checked(os.ReadFile(name))), "\r", ""), "\n")
}

type metrics map[string]int64

func measure(fields []string, required string) metrics {
	v := metrics{}
	for _, field := range fields {
		k, val, ok := strings.Cut(field, "=")
		_, dup := v[k]
		need(ok && !dup && k != "", field)
		v[k] = num(val)
	}
	for _, k := range strings.Fields(required) {
		_, ok := v[k]
		need(ok, "missing "+k)
	}
	return v
}

type reference struct {
	prompt, input, text string
	top                 []string
	mac                 []string
}

func referenceAt(path string) reference {
	var ref reference
	for _, line := range read(path) {
		a := strings.Fields(line)
		switch {
		case strings.HasPrefix(line, "MAC INPUT "):
			ref.input = strings.Trim(strings.TrimPrefix(line, "MAC INPUT "), "[]")
		case strings.HasPrefix(line, "MAC TOKEN "):
			ref.mac = append(ref.mac, a[3])
		case strings.HasPrefix(line, "MAC TEXT "):
			ref.text = strings.TrimPrefix(line, "MAC TEXT ")
		case strings.HasPrefix(line, "REQUEST "):
			_, s, ok := strings.Cut(line, "prompt=")
			need(ok, line)
			ref.prompt = checked(strconv.Unquote(s))
		case len(a) > 3 && a[0] == "QEMU" && a[2] == "TOKEN":
			ref.top = append(ref.top, strings.Join(a[4:8], " "))
		}
	}
	need(ref.prompt != "" && ref.input != "" && ref.text != "" && len(ref.top) == 6 && len(ref.mac) == 6, path)
	for j, v := range ref.top {
		need(strings.Fields(v)[0] == ref.mac[j], "reference disagreement")
	}
	return ref
}

type trial struct {
	question    int
	mode        string
	input, text string
	phases      []metrics
	times       []int64
	top         []string
	stats       metrics
	wall        int64
}

const phases = "unpack embed cpu prep wait collect gpu_lo gpu_hi overlap_lo overlap_hi"
const reported = phases + " other"

// The GPU clock runs concurrently with the ARM. Only non-overlapping
// phases on the ARM belong in the wall-time sum. The embedding is a
// subset of unpack. Use raw microseconds before any display rounding.
func remainder(p metrics, elapsed int64) int64 {
	need(elapsed > 0 && p["gpu_hi"] <= elapsed, "impossible elapsed time")
	need(p["overlap_lo"] <= p["gpu_lo"] &&
		p["overlap_hi"]-p["overlap_lo"] <= p["gpu_hi"]-p["gpu_lo"], "impossible overlap interval")
	for _, name := range []string{"unpack", "cpu", "prep", "wait", "collect"} {
		need(p[name] <= elapsed, "phase sum exceeds elapsed at "+name)
		elapsed -= p[name]
	}
	return elapsed
}

func (t *trial) gpu() bool     { return strings.Contains("BCE", t.mode) }
func (t *trial) overlap() bool { return strings.Contains("CE", t.mode) }
func (t *trial) step(p metrics) {
	need(p["frames"] == 265 && p["unpack"] > 0 && p["embed"] <= p["unpack"], "unpack")
	if t.gpu() {
		need(p["calls"] == 265 && p["cpu"] == 0 && p["prep"] > 0 && p["collect"] > 0 &&
			p["gpu_hi"] >= p["gpu_lo"] && p["gpu_lo"] > 0 && p["overlap_hi"] >= p["overlap_lo"] &&
			p["overlap_hi"] <= p["gpu_hi"] && p["overlap_hi"] <= p["unpack"]+26500 &&
			p["v3d"] > 0 && p["v3d"] < 0xffffffff, "GPU bounds")
		if t.overlap() {
			need(p["ahead"] == 264 && p["overlap_lo"] > 0, "no measured concurrent work")
		} else {
			need(p["ahead"] == 0 && p["overlap_hi"] == 0, "serial overlap")
		}
	} else {
		need(p["cpu"] > 0, "CPU time")
		for _, k := range strings.Fields("calls ahead prep wait collect gpu_lo gpu_hi overlap_lo overlap_hi") {
			need(p[k] == 0, "unexpected GPU accounting "+k)
		}
	}
	t.phases = append(t.phases, p)
}
func (t *trial) finish(ref reference) {
	s := t.stats
	need(t.input == ref.input && len(t.top) == 6 && len(t.phases) == 6 && len(t.times) == 6, "missing input or tokens")
	need(t.text == ref.text, "text mismatch "+t.text)
	need(s["tokens"] == 6 && s["eos"] == 0 && t.times[0] == s["first_us"] && t.times[5] == s["total_us"] &&
		t.times[5]-t.times[0] == s["decode_us"], "timing or length")
	need(s["boost_error"] == 0 && s["flags"]&15 == 0 && s["load_us"] > 0 && s["sd_mode"] > 0, "bad clock status")
	for _, k := range []string{"run_arm", "end_arm", "idle_arm"} {
		hz := int64(1000000000)
		if k == "idle_arm" {
			hz = 700000000
		}
		need(s[k] > hz*98/100 && s[k] < hz*102/100, "unexpected ARM frequency")
	}
	for i, v := range t.top {
		need(strings.Fields(v)[0] == ref.mac[i], "token differs from Mac "+v)
		if !t.gpu() {
			need(v == ref.top[i], "CPU top-2 bits "+v)
		}
	}
}
func parse(name string, refs []reference, log io.Writer) []trial {
	var trials []trial
	var t *trial
	orders := []string{"ABCDEF", "EDCBAF", "CDEABF"}
	var audit, cases, values, done, slots, finished int64
	var pass, complete bool
	var stage int
	var levels int
	for _, line := range read(name) {
		a := strings.Fields(line)
		if len(a) == 0 {
			continue
		}
		need(!complete, "extra data after completion")
		switch a[0] {
		case "SLOT":
			need(num(a[1]) == slots && slots == done, line)
			slots++
		case "AUDIT":
			audit = min(audit+16, 339)
			need(len(a) == 3 && num(a[1]) == audit && a[2] == "339" && done == 0, line)
		case "CHECK":
			p := measure(a[1:], "frame m n k g gpu_us")
			need(audit == 339 && done == 1 && !pass && p["gpu_us"] > 0 && p["m"] > 0 && p["k"] > 0 && p["g"] > 0, line)
			cases++
			values += p["m"] * p["n"]
		case "PASS":
			p := measure(a[1:], "cases values max_norm_e9 v3d")
			need(!pass && cases == p["cases"] && values == p["values"] && cases == 28 && values == 33408 && p["max_norm_e9"] <= 1000000 && p["v3d"] > 0, line)
			pass = true
			fmt.Fprintln(log, line)
		case "TRIAL":
			id := len(trials)
			q := id / 6
			need(pass && done == int64(2+id) && id < 18 && (slots > 0 || finished == int64(id)), line)
			mode := string(orders[q][id%6])
			need(line == fmt.Sprintf("TRIAL %d %s %q", q+1, mode, refs[q].prompt), line)
			trials = append(trials, trial{question: q + 1, mode: mode})
			t = &trials[id]
			stage = 0
			levels = 0
		case "INPUT":
			need(t != nil && stage == 0, line)
			t.input = strings.TrimPrefix(line, "INPUT ")
			stage = 1
		case "LAYER":
			need(t != nil && stage == 1 && len(a) == 3 && num(a[2]) == int64(6*(levels+1)) &&
				num(a[1]) == int64(len(strings.Fields(t.input))+len(t.top)), line)
			levels++
		case "PROFILE":
			need(t != nil && stage == 1 && levels == 4 && a[1] == t.mode && num(a[2]) == int64(1+len(t.top)), line)
			t.step(measure(a[3:], phases+" frames calls ahead v3d"))
			stage = 2
		case "TOKEN":
			need(stage == 2 && len(a) == 7 && num(a[1]) == int64(1+len(t.top)), line)
			tm := num(a[6])
			var prev int64
			if n := len(t.times); n > 0 {
				prev = t.times[n-1]
			}
			p := t.phases[len(t.times)]
			p["other"] = remainder(p, tm-prev)
			need(score(a[3]) >= score(a[5]) && a[2] != a[4], line)
			t.times = append(t.times, tm)
			t.top = append(t.top, strings.Join(a[2:6], " "))
			levels = 0
			stage = 1
		case "TEXT":
			need(stage == 1 && levels == 0 && len(t.top) == 6, line)
			t.text = strings.TrimPrefix(line, "TEXT ")
			stage = 3
		case "STATS":
			need(stage == 3, line)
			t.stats = measure(a[1:], "tokens eos first_us decode_us total_us run_arm end_arm idle_arm boost_error temp_mc flags sd_mode load_us")
			t.finish(refs[t.question-1])
			stage = 4
		case "[done]":
			if done == 0 {
				need(audit == 339, "audit incomplete")
			} else if done == 1 {
				need(pass, "check incomplete")
			} else {
				need(stage == 4, "incomplete trial")
				stage = 5
			}
			done++
		case "RESULT":
			need(slots == 0 && stage == 5 && len(a) >= 8, line)
			p := measure(a[1:7], "tokens first_us decode_us total_us wall_first_us wall_us")
			for _, k := range strings.Fields("tokens first_us decode_us total_us") {
				need(p[k] == t.stats[k], line)
			}
			t.wall = p["wall_us"]
			need(a[7] == fmt.Sprintf("tok_s=%.5f", 5e6/float64(t.stats["decode_us"])), line)
			finished++
			stage = 6
		case "COMPLETE":
			need(line == "COMPLETE trials=18" && done == 20 && len(trials) == 18 && (slots == 20 || finished == 18), line)
			complete = true
		case "SD", "boot", "checking", "pi-llm":
		default:
			panic("invalid trace: " + line)
		}
	}
	need(complete, "truncated transcript")
	return trials
}

type group struct {
	first        []int64
	total        []int64
	delta        []int64
	mean         []float64
	phases       metrics
	prefill      metrics
	ahead, calls int64
	err          float64
	second       int
}

func (g *group) add(t trial, ref reference) {
	if g.phases == nil {
		g.phases = metrics{}
		g.prefill = metrics{}
	}
	g.first = append(g.first, t.times[0])
	g.total = append(g.total, t.times[5])
	g.mean = append(g.mean, float64(t.stats["decode_us"])/5e6)
	for i, p := range t.phases {
		sums := g.phases
		if i == 0 {
			sums = g.prefill
		} else {
			g.delta = append(g.delta, t.times[i]-t.times[i-1])
		}
		for k, v := range p {
			sums[k] += v
		}
		g.calls += p["calls"]
		g.ahead += p["ahead"]
		actual, want := strings.Fields(t.top[i]), strings.Fields(ref.top[i])
		g.err = max(g.err, math.Abs(score(actual[1])-score(want[1])))
		if actual[2] == want[2] {
			g.second++
		}
	}
}
func sum(x []int64) int64 {
	var s int64
	for _, v := range x {
		s += v
	}
	return s
}
func seconds(x int64, n int) string { return fmt.Sprintf("%.6f", float64(x)/1e6/float64(n)) }
func speed(x []int64) float64       { return 1e6 * float64(len(x)) / float64(sum(x)) }
func table(w *csv.Writer, row []string) {
	if err := w.Write(row); err != nil {
		panic(err)
	}
}
func main() {
	name := dir + "pi.log"
	if len(os.Args) == 2 {
		name = os.Args[1]
	} else if len(os.Args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: verify [transcript.log]")
		os.Exit(2)
	}
	summarize(name, os.Stdout, os.Stderr)
}

func summarize(name string, outputCSV, log io.Writer) {
	refs := []reference{referenceAt(zero + "development.log"), referenceAt(zero + "confirm.log"), referenceAt(dir + "reference.log")}
	rows := parse(name, refs, log)
	modes := map[string]*group{}
	same := map[string][]string{}
	var calls, ahead, clocks, temps []int64
	var extras int
	var output [][]string
	var load int64
	for i, t := range rows {
		ref := refs[t.question-1]
		key := fmt.Sprintf("%d/%t", t.question, t.gpu())
		if v, ok := same[key]; ok {
			need(slices.Equal(v, t.top), "nondeterministic top-2 bits for "+key)
		}
		same[key] = t.top
		if t.stats["load_us"] != load {
			extras++
			load = t.stats["load_us"]
		}
		clocks = append(clocks, t.stats["run_arm"], t.stats["end_arm"])
		temps = append(temps, t.stats["temp_mc"])
		if modes[t.mode] == nil {
			modes[t.mode] = &group{}
		}
		modes[t.mode].add(t, ref)
		g := &group{}
		g.add(t, ref)
		calls = append(calls, g.calls)
		ahead = append(ahead, g.ahead)
		for k, tag := range []string{"first", "decode"} {
			p := g.prefill
			times := g.first
			if k == 1 {
				p = g.phases
				times = g.delta
			}
			n := len(times)
			row := strings.Fields(fmt.Sprintf("%d %d %s %s %d", i+1, t.question, t.mode, tag, n))
			row = append(row, seconds(sum(times), n), seconds(slices.Min(times), 1), seconds(slices.Max(times), 1))
			for _, f := range strings.Fields(reported) {
				row = append(row, seconds(p[f], n))
			}
			row = append(row, fmt.Sprint(p["calls"]), fmt.Sprint(p["ahead"]), fmt.Sprint(p["v3d"]/int64(n)))
			for _, f := range strings.Fields("run_arm end_arm idle_arm temp_mc flags sd_mode load_us") {
				row = append(row, fmt.Sprint(t.stats[f]))
			}
			wall := ""
			if t.wall > 0 {
				wall = seconds(t.wall, 1)
			}
			row = append(row, seconds(t.times[5], 1), wall, t.text)
			output = append(output, row)
		}
	}
	w := csv.NewWriter(outputCSV)
	table(w, strings.Fields("trial question mode phase count mean_s min_s max_s unpack_s embed_s cpu_s prep_s wait_s collect_s gpu_lo_s gpu_hi_s overlap_lo_s overlap_hi_s other_s calls ahead v3d_hz run_arm_hz end_arm_hz idle_arm_hz temp_mc flags sd_mode load_us trial_s wall_s text"))
	for _, r := range output {
		table(w, r)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		panic(err)
	}
	fmt.Fprintf(log, "trials=%d predictions=%d gpu_calls=%d prefetch=%d load_sequences=%d arm_hz=%d..%d temp_mc=%d..%d\n", len(rows), len(rows)*6, sum(calls), sum(ahead), extras, slices.Min(clocks), slices.Max(clocks), slices.Min(temps), slices.Max(temps))
	for _, m := range strings.Split("ABCDEF", "") {
		g := modes[m]
		need(g != nil && len(g.delta) == 15, "missing trials")
		d := slices.Clone(g.delta)
		slices.Sort(d)
		fmt.Fprintf(log, "%s ids=18/18 cpu_runner_matches=%d/18 max_abs_top1=%.8f first_s=%s total_s=%s steps=%d decode_us=%d tok_s=%.8f mean_s=%s range_us=%d..%d median_us=%d per_question_s=%.6f\n", m, g.second, g.err, seconds(sum(g.first), 3), seconds(sum(g.total), 3), len(d), sum(d), speed(d), seconds(sum(d), len(d)), d[0], d[len(d)-1], d[len(d)/2], g.mean)
		for i, part := range []metrics{g.prefill, g.phases} {
			fmt.Fprintf(log, "  %s mean_s", []string{"first", "decode"}[i])
			for _, k := range strings.Fields(reported) {
				fmt.Fprintf(log, " %s=%s", k, seconds(part[k], []int{3, 15}[i]))
			}
			fmt.Fprintln(log)
		}
	}
	for _, pair := range []string{"BA", "CB", "CA", "DA", "ED", "EC", "EA", "FD", "FA", "EF"} {
		a, b := modes[pair[:1]], modes[pair[1:]]
		var ratios []float64
		for i := range a.mean {
			ratios = append(ratios, b.mean[i]/a.mean[i])
		}
		fmt.Fprintf(log, "%c/%c speed=%.6fx paired=%.6f first=%.6fx total=%.6fx\n", pair[0], pair[1], speed(a.delta)/speed(b.delta), ratios, float64(sum(b.first))/float64(sum(a.first)), float64(sum(b.total))/float64(sum(a.total)))
	}
}
