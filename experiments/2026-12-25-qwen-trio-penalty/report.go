// Offline analysis of Pi-LLM's --trace stream. No device access.
package main

import (
	"bytes"
	"encoding/hex"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ieee0824/pi-llm/internal/qwen"
)

type record struct {
	id, next      int
	score, runner string
}
type answer struct {
	prompt, text     string
	in, ids, elapsed []int
	rows             []record
	s                map[string]int
	wall             int
}

func check(ok bool, format string, args ...any) {
	if !ok {
		panic(fmt.Sprintf(format, args...))
	}
}
func readFile(path string) string {
	b, e := os.ReadFile(path)
	if e != nil {
		panic(e)
	}
	return string(b)
}
func number(s string) int {
	n, e := strconv.Atoi(s)
	if e != nil {
		panic(e)
	}
	return n
}
func stats(fields []string) map[string]int {
	m := make(map[string]int)
	for _, v := range fields {
		k, x, ok := strings.Cut(v, "=")
		_, dup := m[k]
		check(ok && !dup, "unexpected field %q", v)
		m[k] = number(x)
	}
	return m
}
func finite(word string) bool {
	v, e := strconv.ParseUint(word, 16, 32)
	return len(word) == 8 && e == nil && uint32(v)&0x7f800000 != 0x7f800000
}
func parse(path, condition, prompt string, old bool, tok *qwen.Tokenizer) answer {
	return parseLimit(path, condition, prompt, old, tok, 256)
}
func parseLimit(path, condition, prompt string, old bool, tok *qwen.Tokenizer, limit int) answer {
	a := answer{prompt: prompt}
	var pieces bytes.Buffer
	count, done, banner := 0, false, false
	for _, line := range strings.Split(strings.TrimSuffix(readFile(path), "\n"), "\n") {
		f := strings.Fields(line)
		check(len(f) > 0 && a.wall == 0, "corrupt or extra data in %s", path)
		switch f[0] {
		case "INPUT":
			check(len(a.in) == 0 && len(f) > 29, "input framing in %s", path)
			for _, v := range f[1:] {
				a.in = append(a.in, number(v))
			}
		case "TOKEN":
			check(len(f) == 7 && number(f[1]) == len(a.rows)+1 && count == len(a.rows) && finite(f[3]) && finite(f[5]), "bad token in %s", path)
			id, next, t := number(f[2]), number(f[4]), number(f[6])
			check(id >= 0 && id < 151665 && next >= 0 && next < 151665 && next != id && t > 0 && (len(a.rows) == 0 || t >= a.elapsed[len(a.rows)-1]), "bad ID or clock in %s", path)
			a.rows = append(a.rows, record{id, next, f[3], f[5]})
			a.elapsed = append(a.elapsed, t)
		case "PIECE":
			count++
			check(len(f) == 4 && count == len(a.rows) && number(f[1]) == count && number(f[2]) == a.rows[count-1].id, "bad piece in %s", path)
			id := a.rows[count-1].id
			if id == 151643 || id == 151645 {
				check(f[3] == "-", "unexpected EOS piece in %s", path)
			} else {
				raw, err := hex.DecodeString(f[3])
				check(err == nil && len(a.ids) == count-1, "piece after EOS or bad hex in %s", path)
				pieces.Write(raw)
				a.ids = append(a.ids, id)
			}
		case "STATS":
			check(a.s == nil && count > 0, "bad stats in %s", path)
			a.s = stats(f[1:])
		case "[done]":
			check(!done && a.s != nil, "bad terminator in %s", path)
			done = true
		case "RESULT":
			hdr, quoted, ok := strings.Cut(line, " text=")
			text, e := strconv.Unquote(quoted)
			check(ok && e == nil && text == strings.ToValidUTF8(pieces.String(), "�") && done, "text mismatch in %s", path)
			a.text = text
			head, _, _ := strings.Cut(hdr, " tok_s=")
			values := stats(strings.Fields(head)[1:])
			for _, key := range []string{"tokens", "first_us", "decode_us", "total_us"} {
				check(values[key] == a.s[key], "%s mismatch in %s", key, path)
			}
			a.wall = values["wall_us"]
		case "pi-llm":
			check(!banner && line == "pi-llm / qwen2.5-coder 0.5B QW41", "wrong banner in %s", path)
			banner = true
		case "greedy", "LAYER", "TEXT":
		default:
			panic("unexpected trace in " + path + ": " + line)
		}
	}
	s := a.s
	for _, key := range strings.Fields("tokens eos first_us decode_us total_us run_arm end_arm idle_arm boost_error flags temp_mc v3d proposed verified shortlist offered full_rescan search_n sd_mode attention_jobs") {
		_, ok := s[key]
		check(ok, "missing %s in %s", key, path)
	}
	check(banner && len(a.in) > 0 && count == len(a.rows) && count == s["tokens"] && count > 1 && count <= limit && a.wall > 0 && count-len(a.ids) == s["eos"] && s["eos"] <= 1 && (count == limit || s["eos"] == 1), "incomplete %s", path)
	check(s["sd_mode"] == 0 && s["attention_jobs"] > 0 && s["offered"] > 0, "expected GPU and RAM in %s", path)
	check(s["first_us"] == a.elapsed[0] && s["total_us"] == a.elapsed[count-1] && s["decode_us"] == s["total_us"]-s["first_us"] && s["decode_us"] > 0, "clock mismatch in %s", path)
	check(s["flags"] == 0 && s["boost_error"] == 0 && s["temp_mc"] > 0 && s["temp_mc"] < 79000, "device alert in %s", path)
	for k, want := range map[string]int{"run_arm": 1000000000, "end_arm": 1000000000, "idle_arm": 700000000, "v3d": 300000000} {
		check(math.Abs(float64(s[k]-want)) <= 5000, "clock %s in %s", k, path)
	}
	check(s["verified"] >= 0 && s["verified"] <= s["proposed"] && s["verified"]+s["proposed"] <= count-1, "bad speculative counts in %s", path)
	if !old {
		want, known := map[string][2]int{"A": {100, 1}, "B": {105, 1}, "C": {110, 1}, "D": {120, 4}, "ones-off": {100, 4}}[condition]
		check(known, "unknown condition in %s", path)
		check(s["repeat_x100"] == want[0] && s["repeat_n"] == want[1], "penalty mismatch in %s", path)
	}
	if tok != nil {
		check(slices.Equal(a.in, tok.Prompt(prompt)) && a.text == tok.Decode(a.ids), "tokenizer mismatch in %s", path)
	}
	return a
}

// Each occurrence after the first is a duplicate, including overlaps.
// A new map per answer prevents cross-question matches.
func rep4(ids []int) (int, int) {
	total := max(len(ids)-3, 0)
	seen := map[[4]int]bool{}
	for i := 0; i < total; i++ {
		seen[[4]int(ids[i:i+4])] = true
	}
	return total - len(seen), total
}

// Is there a contiguous run of at least 3 complete copies of a block,
// covering >=24 output tokens? A final partial copy is not required.
func loop(ids []int) (period, span int) {
	for p := 1; p <= 64 && 3*p <= len(ids); p++ {
		run := 0
		for i := p; i < len(ids); i++ {
			if ids[i] != ids[i-p] {
				run = 0
				continue
			}
			run++
			whole := (run/p + 1) * p
			if whole >= 24 && whole >= 3*p && whole > span {
				period, span = p, whole
			}
		}
	}
	return
}

type group struct {
	count, eos, loops, tokens, visible, steps, us, first, total, peak, wall int
	hits, proposed, search, rescan, short, offered                          int
	dup, windows, prefixDup, prefixWindows, prefixSteps, prefixUS           int
	speeds                                                                  []float64
}

func (g *group) add(a answer, common int) {
	s := a.s
	g.count++
	g.eos += s["eos"]
	g.tokens += s["tokens"]
	g.visible += len(a.ids)
	g.steps += s["tokens"] - 1
	g.us += s["decode_us"]
	g.first += s["first_us"]
	g.total += s["total_us"]
	g.peak = max(g.peak, s["temp_mc"])
	g.wall += a.wall
	g.proposed += s["proposed"]
	g.hits += s["verified"]
	g.search += s["search_n"]
	g.rescan += s["full_rescan"]
	g.short += s["shortlist"]
	g.offered += s["offered"]
	d, n := rep4(a.ids)
	g.dup += d
	g.windows += n
	if p, _ := loop(a.ids); p != 0 {
		g.loops++
	}
	d, n = rep4(a.ids[:common])
	g.prefixDup += d
	g.prefixWindows += n
	if common >= 2 {
		g.prefixSteps += common - 1
		g.prefixUS += a.elapsed[common-1] - a.elapsed[0]
	}
	g.speeds = append(g.speeds, ratio(s["tokens"]-1, s["decode_us"])*1e6)
}
func ratio(a, b int) float64 {
	if b == 0 {
		return math.NaN()
	}
	return float64(a) / float64(b)
}
func (g group) row() string {
	return fmt.Sprintf("%d\t%d\t%d\t%d\t%d\t%.6f\t%.6f\t%.6f\t%.6f\t%.3f\t%.3f\t%.6f\t%d\t%d\t%.4f\t%d\t%d\t%.4f\t%.6f\t%d\t%d\t%d\t%.4f\t%d\t%d\t%d\t%d\t%.3f",
		g.count, g.eos, g.visible, g.steps, g.us, 1e6*ratio(g.steps, g.us), slices.Min(g.speeds), slices.Max(g.speeds), 1e-6*ratio(g.first, g.count), float64(g.total)/1e6, float64(g.wall)/1e6, 1e6*ratio(g.tokens, g.total),
		g.dup, g.windows, 100*ratio(g.dup, g.windows), g.prefixDup, g.prefixWindows, 100*ratio(g.prefixDup, g.prefixWindows), 1e6*ratio(g.prefixSteps, g.prefixUS),
		g.loops, g.hits, g.proposed, 100*ratio(g.hits, g.proposed), g.short, g.offered, g.search, g.rescan, float64(g.peak)/1000)
}

const columns = "answers\teos\tvisible\tpost_first\tdecode_us\tdecode_tok_s\tmin_tok_s\tmax_tok_s\tmean_first_s\ttotal_s\twall_s\toverall_tok_s\tduplicates\twindows\trep4_pct\tcommon_duplicates\tcommon_windows\tcommon_rep4_pct\tcommon_tok_s\tloop_answers\tverified\tproposed\taccepted_pct\tshortlist\toffered\tsearch_n\tfull_rescan\tpeak_c"

func verifyStatus(path, crc string) {
	t := readFile(path)
	check((crc == "616d01b8") == strings.Contains(t, "greedy_penalty=true\n"), "wrong capabilities in %s", path)
	for _, v := range []string{"source=ram image_crc=" + crc + " model_bytes=309012032 model_crc=be34a60c valid=true phase=idle ", "mode=Y gpu_checked=true ", "layout=qw41\n", "context=4096 kv=BF16"} {
		check(strings.Contains(t, v), "unexpected firmware in %s", path)
	}
}
func expected(stage string, n int) []string {
	var order []string
	if stage == "dev" || stage == "old" {
		for i := 0; i < n; i++ {
			order = append(order, fmt.Sprintf("%d-A", i+1))
		}
		if stage == "old" {
			return order
		}
	}
	conditions := "ABCD"
	if stage == "dev" {
		conditions = "BCD"
	}
	for i := 0; i < n; i++ {
		for j := 0; j < len(conditions); j++ {
			k := (i + j) % len(conditions)
			if stage == "check2" {
				k = (i + 3 - j) % 4
			}
			order = append(order, fmt.Sprintf("%d-%c", i+1, conditions[k]))
		}
	}
	return order
}

func main() {
	root := flag.String("root", "experiments/2026-12-25-qwen-trio-penalty", "question files and device traces")
	out := flag.String("out", "build/qwen-trio-penalty/tables", "output folder")
	tk := flag.String("tokenizer", "", "optional Qwen tokenizer directory for independent ID checks")
	stop := flag.String("through", "check2", "last complete run (old, dev, check1, check2)")
	flag.Parse()
	var tok *qwen.Tokenizer
	if *tk != "" {
		t, err := qwen.OpenTokenizer(*tk)
		if err != nil {
			panic(err)
		}
		tok = t
	}
	var summary, rows, segments, diagnostic strings.Builder
	diagnostic.WriteString(diagnosticHeader)
	fmt.Fprintln(&segments, "run\tquestion\tcondition\tperiod\tsection\tfirst_step\tlast_step\tsteps\tdecode_us\ttok_s\tunder_10ms\tmax_fast_us\tmin_slow_us\tverified_answer")
	fmt.Fprintf(&summary, "run\tcondition\t%s\n", columns)
	fmt.Fprintf(&rows, "run\tquestion\tcondition\tcommon_visible\tloop_period\tloop_span\t%s\n", columns)
	var first, held map[string]answer
	views := map[string]map[string]answer{}
	var both [4]group
	allStages := []string{"old", "dev", "check1", "check2"}
	check(slices.Contains(allStages, *stop), "unknown run")
	for _, stage := range allStages {
		path := filepath.Join(*root, "device", stage)
		crc := "616d01b8"
		if stage == "old" {
			crc = "5e665404"
		}
		for _, v := range []string{"before", "after"} {
			verifyStatus(filepath.Join(path, v+".txt"), crc)
		}
		file, n := "heldout", 8
		if stage == "old" || stage == "dev" {
			file, n = "dev", 4
		}
		prompts := strings.Split(strings.TrimSpace(readFile(filepath.Join(*root, file+".txt"))), "\n")
		check(len(prompts) == n, "bad prompt count")
		order := expected(stage, n)
		check(slices.Equal(strings.Fields(readFile(filepath.Join(path, "order.txt"))), order), "unexpected run order in %s", stage)
		runs := map[string]answer{}
		for _, key := range order {
			q, c, _ := strings.Cut(key, "-")
			a := parse(filepath.Join(path, key+".log"), c, prompts[number(q)-1], stage == "old", tok)
			var ref *answer
			if stage == "dev" && c == "A" {
				b := first[key]
				ref = &b
			}
			if stage == "check2" {
				b := held[key]
				ref = &b
			}
			if ref != nil {
				check(slices.Equal(a.in, ref.in) && slices.Equal(a.rows, ref.rows) && a.text == ref.text, "token IDs, scores or text changed: %s %s", stage, key)
				for _, s := range []string{"proposed", "verified", "offered", "shortlist", "full_rescan", "search_n"} {
					check(a.s[s] == ref.s[s], "decision counter %s changed in %s %s", s, stage, key)
				}
			}
			runs[key] = a
		}
		if stage == "old" {
			first = runs
		}
		if stage == "check1" {
			held = runs
		}
		if stage != "old" {
			views[stage] = runs
			diagnose(&diagnostic, stage, "all", runs, 1, n)
			if file == "heldout" {
				diagnose(&diagnostic, stage, "code", runs, 1, 4)
				diagnose(&diagnostic, stage, "explain", runs, 5, 8)
			}
		}
		conditions := "ABCD"
		if stage == "old" {
			conditions = "A"
		}
		var total [4]group
		for i := 1; i <= n; i++ {
			key := fmt.Sprintf("%d-", i)
			a := runs[key+"A"]
			common := len(a.ids)
			for _, c := range conditions {
				x := runs[key+string(c)]
				check(slices.Equal(a.in, x.in) && a.rows[0] == x.rows[0], "input or first prediction changed on %s %d %c", stage, i, c)
				common = min(common, len(x.ids))
			}
			for idx, c := range conditions {
				a := runs[key+string(c)]
				total[idx].add(a, common)
				if file == "heldout" {
					both[idx].add(a, common)
				}
				var single group
				single.add(a, common)
				period, span := loop(a.ids)
				if period > 0 {
					segmentsFor(&segments, stage, i, c, a, period)
				}
				fmt.Fprintf(&rows, "%s\t%d\t%c\t%d\t%d\t%d\t%s\n", stage, i, c, common, period, span, single.row())
			}
		}
		for i, c := range conditions {
			check(total[i].hits > 0, "lookahead inactive in %s %c", stage, c)
			fmt.Fprintf(&summary, "%s\t%c\t%s\n", stage, c, total[i].row())
		}
		if stage == *stop {
			break
		}
	}
	if *stop == "check2" {
		for i, c := range "ABCD" {
			fmt.Fprintf(&summary, "combined\t%c\t%s\n", c, both[i].row())
		}
	}
	if err := os.MkdirAll(*out, 0755); err != nil {
		panic(err)
	}
	for name, s := range map[string]string{"summary.tsv": summary.String(), "questions.tsv": rows.String(), "segments.tsv": segments.String(), "diagnostics.tsv": diagnostic.String()} {
		if err := os.WriteFile(filepath.Join(*out, name), []byte(s), 0644); err != nil {
			panic(err)
		}
	}
	writePage(*out, views)
	fmt.Print(summary.String())
}

// Only split genuine periodic suffixes. These device clock deltas include
// serial work. Match the number of very short deltas to the firmware's
// independent hit counter before interpreting them as second positions.
func segmentsFor(w *strings.Builder, stage string, q int, c rune, a answer, p int) {
	n := len(a.ids)
	j := n
	for j > p && a.ids[j-1] == a.ids[j-1-p] {
		j--
	}
	start := j - p
	if start < 2 || n-start < 24 || (n-start)/p < 3 {
		return
	}
	hits := 0
	for i := 1; i < len(a.elapsed); i++ {
		if a.elapsed[i]-a.elapsed[i-1] < 10000 {
			hits++
		}
	}
	check(hits == a.s["verified"], "short-step count differs from board in %s/%d-%c", stage, q, c)
	emit := func(tag string, from, to int) {
		us := a.elapsed[to-1] - a.elapsed[from-1]
		fast, hi, lo := 0, 0, 0
		for i := from; i < to; i++ {
			dt := a.elapsed[i] - a.elapsed[i-1]
			if dt < 10000 {
				fast++
				hi = max(hi, dt)
			} else if lo == 0 || dt < lo {
				lo = dt
			}
		}
		fmt.Fprintf(w, "%s\t%d\t%c\t%d\t%s\t%d\t%d\t%d\t%d\t%.6f\t%d\t%d\t%d\t%d\n", stage, q, c, p, tag, from+1, to, to-from, us, 1e6*ratio(to-from, us), fast, hi, lo, hits)
	}
	emit("before", 1, start)
	emit("suffix", start, n)
}
