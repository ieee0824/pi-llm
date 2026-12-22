// Compare two firmware modes on the same prompts. Verify both ranked
// IDs and their score bits for every token before reporting throughput.
package main

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
)

type sample struct {
	prompt, mode, input, answer                                                                     string
	scores                                                                                          []string
	first, decode, total, firstDecode, restDecode, firstWait, restWait, run, end, idle, temp, flags int
	firstCollect, restCollect                                                                       int
	profiles, last                                                                                  int
	done                                                                                            bool
}

func check(ok bool, msg string, args ...any) {
	if !ok {
		panic(fmt.Sprintf(msg, args...))
	}
}
func number(s string) int {
	n, e := strconv.Atoi(s)
	check(e == nil && n >= 0, "bad integer %q", s)
	return n
}
func fields(p []string) map[string]int {
	values := map[string]int{}
	for _, x := range p {
		k, v, ok := strings.Cut(x, "=")
		_, dup := values[k]
		check(ok && !dup, "malformed field %q", x)
		values[k] = number(v)
	}
	return values
}

// Allow an explicitly requested, narrow tolerance for the *measured*
// mailbox rate. Keep the original exact comparison as the default.
// Firmware clock-request failures and device flags always veto a trial.
func nearClock(hz, target, ppm int) bool {
	limit := target / 1_000_000 * ppm
	return hz >= target-limit && hz <= target+limit
}
func load(r io.Reader, limit, ppm int, allowEOS bool) []sample {
	var out []sample
	sc := bufio.NewScanner(r)
	var t *sample
	for sc.Scan() {
		line := sc.Text()
		f := strings.Fields(line)
		check(len(f) > 0, "blank line")
		if f[0] == "TRIAL" {
			check(t == nil, "incomplete previous trial")
			v := strings.SplitN(line, " ", 4)
			check(len(v) == 4, "bad trial %s", line)
			prompt, e := strconv.Unquote(v[3])
			check(e == nil && prompt != "", "invalid prompt")
			t = &sample{prompt: prompt, mode: v[2]}
			continue
		}
		check(t != nil, "data outside trial %q", line)
		switch f[0] {
		case "pi-llm", "LAYER":
		case "INPUT":
			check(t.input == "" && len(f) >= 5, "input")
			t.input = line
		case "PROFILE":
			t.profiles++
			check(len(f) >= 4 && f[1] == t.mode && number(f[2]) == t.profiles, "profile order")
			p := fields(f[3:])
			check(p["unpack"] > 0 && p["calls"] == p["frames"] && p["v3d"] > 0, "invalid gpu profile")
			if t.profiles == 1 {
				t.firstCollect = p["collect"]
				t.firstDecode = p["unpack"]
				t.firstWait = p["wait"]
			} else {
				t.restCollect += p["collect"]
				t.restDecode += p["unpack"]
				t.restWait += p["wait"]
			}
		case "TOKEN":
			check(len(f) == 7 && number(f[1]) == len(t.scores)+1 && len(t.scores)+1 == t.profiles, "token order")
			t.scores = append(t.scores, strings.Join(f[2:6], " "))
			check(number(f[6]) > t.last, "nonmonotonic timer")
			t.last = number(f[6])
			if len(t.scores) == 1 {
				t.first = t.last
			}
		case "TEXT":
			t.answer = strings.TrimPrefix(line, "TEXT ")
		case "STATS":
			p := fields(f[1:])
			n := len(t.scores)
			if allowEOS {
				check(n >= 2 && n <= limit, "invalid number of tokens")
				for i, score := range t.scores {
					check((strings.Fields(score)[0] == "2") == (i == n-1 && p["eos"] == 1), "invalid EOS position")
				}
				check(p["eos"] == 1 || (p["eos"] == 0 && n == limit), "early stop without EOS")
			} else {
				check(n == limit, "expected %d tokens, got %d", limit, n)
			}
			check(p["tokens"] == n && t.first == p["first_us"] && t.last == p["total_us"] && p["decode_us"]+t.first == t.last, "timing mismatch")
			check(p["boost_error"] == 0 && p["flags"]&15 == 0 && nearClock(p["run_arm"], 1_000_000_000, ppm) && nearClock(p["end_arm"], 1_000_000_000, ppm) && nearClock(p["idle_arm"], 700_000_000, ppm), "invalid clock reading run=%d end=%d idle=%d boost_error=%d flags=%d", p["run_arm"], p["end_arm"], p["idle_arm"], p["boost_error"], p["flags"])
			t.decode, t.total, t.temp, t.flags = p["decode_us"], t.last, p["temp_mc"], p["flags"]
			t.run, t.end, t.idle = p["run_arm"], p["end_arm"], p["idle_arm"]
		case "[done]":
			check(t.input != "" && t.answer != "" && t.total > 0, "no answer or statistics")
			t.done = true
		case "RESULT":
			check(t.done, "missing done line")
			out = append(out, *t)
			t = nil
		default:
			check(false, "unexpected line %q", line)
		}
	}
	check(sc.Err() == nil && t == nil, "incomplete file")
	return out
}

func summarize(in io.Reader, out, report io.Writer, modes string, limit int) {
	summarizeClocks(in, out, report, modes, limit, 0)
}
func summarizeClocks(in io.Reader, out, report io.Writer, modes string, limit, ppm int) {
	compareSamples(load(in, limit, ppm, false), out, report, modes, limit, ppm, false)
}

// Two builds can implement exactly the same external mode. Validate
// both files with their real wire mode before assigning build labels.
// This does not rewrite TRIAL records or accept mixed-mode files.
func compareBuilds(files [2]io.Reader, out, report io.Writer, wire, labels string, limit, ppm int, allowEOS bool) {
	check(len(wire) == 1 && len(labels) == 2 && labels[0] != labels[1] && limit >= 2, "need a wire mode, two different build labels and at least two tokens")
	fmt.Fprintf(report, "wire_mode=%s build_labels=%s\n", wire, labels)
	var rows []sample
	for i, src := range files {
		data := load(src, limit, ppm, allowEOS)
		var first, rest int
		for j := range data {
			t := &data[j]
			check(t.mode == wire && t.flags == 0 && t.firstCollect > 0 && t.restCollect > 0, "wrong mode, flags or missing collection time in build %c", labels[i])
			first += t.firstCollect
			rest += t.restCollect
			t.mode = labels[i : i+1]
		}
		fmt.Fprintf(report, "build=%c first_collect_us=%d rest_collect_us=%d\n", labels[i], first, rest)
		rows = append(rows, data...)
	}
	compareSamples(rows, out, report, labels, limit, ppm, true)
}

func compareSamples(data []sample, out, report io.Writer, modes string, limit, ppm int, builds bool) {
	check(len(modes) == 2 && modes[0] != modes[1] && limit >= 2, "two modes and at least two tokens required")
	if ppm != 0 {
		fmt.Fprintf(report, "measured_clock_tolerance_ppm=%d\n", ppm)
	}
	check(len(data) >= 2 && len(data)%2 == 0, "incomplete pairs")
	// Some comparisons require a full layout change between modes. Pair
	// by exact prompt while keeping the order of first appearance. Preserve
	// the original chronological raw logs, including a reversed second pass.
	var order []string
	pairs := make(map[string][]sample)
	for _, row := range data {
		if _, ok := pairs[row.prompt]; !ok {
			order = append(order, row.prompt)
		}
		pairs[row.prompt] = append(pairs[row.prompt], row)
	}
	w := csv.NewWriter(out)
	emit := func(s ...string) {
		if err := w.Write(s); err != nil {
			panic(err)
		}
	}
	name := "mode"
	if builds {
		name = "build"
	}
	emit(strings.Split("prompt,"+name+",input_tokens,generated,first_us,decode_us,total_us,first_unpack_us,first_wait_us,rest_unpack_us,rest_wait_us,run_arm,end_arm,idle_arm,temp_mc,flags,text", ",")...)
	fst, rest := [2]int{}, [2]int{}
	generated := 0
	for i, prompt := range order {
		rows := pairs[prompt]
		check(len(rows) == 2, "expected two trials for %s, got %d", prompt, len(rows))
		a, b := rows[0], rows[1]
		if a.mode != modes[:1] {
			a, b = b, a
		}
		check(a.mode == modes[:1] && b.mode == modes[1:], "mismatch in pair %d", i+1)
		check(a.input == b.input && a.answer == b.answer && slices.Equal(a.scores, b.scores), "output differs for %s", a.prompt)
		generated += len(a.scores)
		for j, x := range []sample{a, b} {
			fst[j] += x.first
			rest[j] += x.decode
			row := []string{x.prompt, x.mode}
			for _, v := range []int{len(strings.Fields(x.input)) - 1, len(x.scores), x.first, x.decode, x.total, x.firstDecode, x.firstWait, x.restDecode, x.restWait, x.run, x.end, x.idle, x.temp, x.flags} {
				row = append(row, strconv.Itoa(v))
			}
			emit(append(row, x.answer)...)
		}
		fmt.Fprintf(report, "pair=%d first_reduction=%.4f%% decode_reduction=%.4f%%\n", i+1, delta(a.first, b.first), delta(a.decode, b.decode))
	}
	w.Flush()
	if err := w.Error(); err != nil {
		panic(err)
	}
	fmt.Fprintf(report, "matched_pairs=%d matched_tokens=%d matched_top2_id_score=%d\n", len(order), generated, 2*generated)
	for i := range 2 {
		fmt.Fprintf(report, name+"=%s first_us=%d continuation_us=%d total_us=%d continuation_tok_s=%.6f\n", modes[i:i+1], fst[i], rest[i], fst[i]+rest[i], float64(generated-len(order))*1e6/float64(rest[i]))
	}
	fmt.Fprintf(report, "first_reduction=%.4f%% continuation_reduction=%.4f%% overall_reduction=%.4f%%\n", delta(fst[0], fst[1]), delta(rest[0], rest[1]), delta(fst[0]+rest[0], fst[1]+rest[1]))
}
func delta(a, b int) float64 { return 100 * (1 - float64(b)/float64(a)) }
func main() {
	ppm := 0
	if len(os.Args) > 1 && os.Args[1] == "--builds" {
		check(len(os.Args) >= 7, "usage: pairs --builds Y AB 12 A.log B.log [--measured] [--allow-eos]")
		allowEOS := false
		for _, flag := range os.Args[7:] {
			switch flag {
			case "--measured":
				ppm = 10
			case "--allow-eos":
				allowEOS = true
			default:
				panic("unknown option " + flag)
			}
		}
		var inputs [2]io.Reader
		for i, path := range os.Args[5:7] {
			f, e := os.Open(path)
			if e != nil {
				panic(e)
			}
			defer f.Close()
			inputs[i] = f
		}
		compareBuilds(inputs, os.Stdout, os.Stderr, os.Args[2], os.Args[3], number(os.Args[4]), ppm, allowEOS)
		return
	}
	if len(os.Args) == 5 && os.Args[4] == "--measured" {
		ppm = 10
	}
	check(len(os.Args) == 4 || ppm != 0, "usage: pairs EG 3 FILE.log [--measured]")
	f, e := os.Open(os.Args[3])
	if e != nil {
		panic(e)
	}
	defer f.Close()
	summarizeClocks(f, os.Stdout, os.Stderr, os.Args[1], number(os.Args[2]), ppm)
}
