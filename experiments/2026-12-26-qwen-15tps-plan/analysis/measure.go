//go:build ignore

// Run with analyze.sh, which supplies the previous experiment's trace parser.
package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/ieee0824/pi-llm/internal/qwen"
)

const (
	root = "experiments/2026-12-26-qwen-15tps-plan"
	old  = "experiments/2026-12-25-qwen-trio-penalty"
)

type sample struct {
	variant, crc, stage, opt, block string
	q, pass                         int
	answer
}

func (s sample) id() string { return fmt.Sprintf("%s/%s/%d", s.stage, s.opt, s.q) }

type statsGroup struct {
	answers  int
	s        map[string]int
	first    []int
	peak     int
	min, max float64
}

func ratio(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}
func speed(n, t int) float64            { return 1e6 * ratio(n, t) }
func (g statsGroup) steps() int         { return g.s["tokens"] - g.answers }
func (g statsGroup) rate() float64      { return speed(g.steps(), g.s["decode_us"]) }
func (g statsGroup) ms() float64        { return .001 * ratio(g.s["decode_us"], g.steps()) }
func (g statsGroup) meanFirst() float64 { return 1e-6 * ratio(g.s["first_us"], g.answers) }
func (g statsGroup) calls() int         { return g.steps() - g.s["verified"] }
func (g statsGroup) cost() float64      { return .001 * ratio(g.s["decode_us"], g.calls()) }

func summarize(rows []sample) statsGroup {
	g := statsGroup{s: map[string]int{}, min: math.Inf(1)}
	for _, r := range rows {
		g.answers++
		s := r.s
		for k, x := range s {
			g.s[k] += x
		}
		g.s["wall_us"] += r.wall
		g.first = append(g.first, s["first_us"])
		g.peak = max(g.peak, s["temp_mc"])
		z := speed(s["tokens"]-1, s["decode_us"])
		g.min = min(g.min, z)
		g.max = max(g.max, z)
	}
	slices.Sort(g.first)
	return g
}
func selectRows(rows []sample, v, c string, pass, skip int) []sample {
	var a []sample
	for _, r := range rows {
		if (v == "" || r.variant == v) && (c == "" || r.opt == c) && (pass == 0 || r.pass == pass) && r.q != skip {
			a = append(a, r)
		}
	}
	return a
}
func groupNames(rows []sample) []string {
	var names []string
	for _, r := range rows {
		if !slices.Contains(names, r.variant) {
			names = append(names, r.variant)
		}
	}
	sort.Strings(names)
	return names
}

func requireSame(a, b answer, where string) {
	check(slices.Equal(a.in, b.in) && len(a.rows) == len(b.rows) && a.s["eos"] == b.s["eos"], "different lengths or input %s", where)
	for i, r := range a.rows {
		check(r == b.rows[i], "token or top-2 mismatch %s step %d: %+v vs %+v", where, i+1, r, b.rows[i])
	}
	check(a.text == b.text, "text mismatch %s", where)
}

func loadBlock(dir string, tok *qwen.Tokenizer) []sample {
	file := func(f string) string { return filepath.Join(dir, f) }
	img := strings.TrimSpace(readFile(file("image.txt")))
	lines := strings.Split(img, "\n")
	var v, crc, stage, order string
	var pass int
	n, err := fmt.Sscanf(lines[len(lines)-1], "variant=%s crc=%s stage=%s pass=%d order=%s", &v, &crc, &stage, &pass, &order)
	check(err == nil && n == 5 && len(crc) == 8 && pass >= 1 && pass <= 4 && slices.Contains([]string{"A", "D", "AD", "DA"}, order), "bad metadata %s", dir)
	if v == "old" {
		check(crc == "616d01b8" && strings.Contains(img, "sha256=3ca221d677d151b4799661b774d074a028d51b2ed8021bc0bcc73d15ab958926\n"), "wrong control %s", dir)
	}
	if v == "profile" {
		check(crc == "647a2171", "wrong instrumented build %s", dir)
	}
	warm := parseLimit(file("warm.log"), "A", "1", false, tok, 2)
	check(len(warm.rows) == 2, "bad warm-up %s", dir)
	var update int
	if stage == "final" {
		check(strings.HasPrefix(readFile(file("warm.log")), gpuCheck), "missing GPU check %s", dir)
		update = bootTime(readFile(file("boot.log")), crc, dir)
	}
	for _, name := range []string{"before.txt", "after.txt"} {
		status := readFile(file(name))
		for _, expected := range []string{"source=ram image_crc=" + crc + " model_bytes=309012032 model_crc=be34a60c valid=true phase=idle ", "greedy_penalty=true\n", "Qwen2.5-Coder-0.5B-Instruct context=4096 kv=BF16 ", "mode=Y gpu_checked=true ", "layout=qw41\n"} {
			check(strings.Contains(status, expected), "missing %s in %s", expected, dir)
		}
	}
	count, limit, questions := 4, 256, old+"/dev.txt"
	switch stage {
	case "dev":
	case "check":
		count, questions = 8, old+"/heldout.txt"
	case "final":
		count, questions = 12, root+"/heldout.txt"
	case "long":
		count, limit, questions = 2, 512, old+"/heldout.txt"
	default:
		panic("unknown stage " + stage)
	}
	prompts := strings.Split(strings.TrimSuffix(readFile(questions), "\n"), "\n")
	listed := strings.Fields(readFile(file("order.txt")))
	check(len(listed) == count*len(order), "incomplete order %s", dir)
	var rows []sample
	for i := range count {
		q := (i+3*(pass-1))%count + 1
		if stage == "long" {
			q *= 4
		}
		for j := 0; j < len(order); j++ {
			c := string(order[(i+j)%len(order)])
			label := fmt.Sprintf("%d-%s", q, c)
			check(listed[len(rows)] == label, "wrong sequence %s %s", dir, label)
			path := file(label + ".log")
			a := parseLimit(path, c, prompts[q-1], false, tok, limit)
			if stage == "final" {
				for _, k := range []string{"load_us", "search_build_us"} {
					check(a.s[k] == warm.s[k] && warm.s[k] > 0, "boot changed %s %s", k, path)
				}
				a.s["boot_update_us"] = update
			}
			if v == "clean" {
				check(a.s["publish_modes"] == 1, "whole-cache clean not active throughout %s", path)
			}
			if v == "profile" || v == "mixprobe" {
				verifyPhases(a, path)
			}
			if v == "meter" {
				verifyPrices(a, path)
			}
			if v == "mixprobe" {
				verifyBudget(a, path)
			}
			if stage == "dev" || stage == "check" {
				ref := "dev"
				if stage == "check" {
					ref = "check1"
				}
				ctl := parse(filepath.Join(old, "device", ref, label+".log"), c, prompts[q-1], false, tok)
				requireSame(ctl, a, path)
			}
			rows = append(rows, sample{v, crc, stage, c, filepath.Base(dir), q, pass, a})
		}
	}
	return rows
}
func load(dirs []string, tok *qwen.Tokenizer) []sample {
	var all []sample
	refs := map[string]answer{}
	images := map[string]string{}
	seen := map[string]bool{}
	for _, dir := range dirs {
		for _, r := range loadBlock(dir, tok) {
			check(len(all) == 0 || r.stage == all[0].stage, "mixed stages")
			if prior, ok := refs[r.id()]; ok {
				requireSame(prior, r.answer, dir)
			} else {
				refs[r.id()] = r.answer
			}
			check(images[r.variant] == "" || images[r.variant] == r.crc, "inconsistent crc %s", r.variant)
			images[r.variant] = r.crc
			k := fmt.Sprintf("%s/%s/%d", r.id(), r.variant, r.pass)
			check(!seen[k], "duplicate %s", k)
			seen[k] = true
			all = append(all, r)
		}
	}
	check(len(all) > 0, "no results")
	return all
}
func table(rows []sample) {
	fmt.Println("variant\topt\tpass\tqueries\tsteps\tdecode_us\ttok_s\tms_step\tproposals\thits\taccepted_pct\tskip_pct\tms_call\tfirst_s\toverall_tok_s\twall_s\tpeak_C\tms_ffn\tms_qkv_o\tms_attn\tms_head\tms_rest")
	for _, v := range groupNames(rows) {
		for _, c := range []string{"A", "D"} {
			for _, p := range []int{1, 2, 3, 4, 0} {
				g := summarize(selectRows(rows, v, c, p, 0))
				if g.answers == 0 {
					continue
				}
				s := g.s
				steps := g.steps()
				ff := s["d_ff"] + s["d_down"]
				proj := s["d_qkv"] + s["d_out"]
				fmt.Printf("%s\t%s\t%d\t%d\t%d\t%d\t%.6f\t%.5f\t%d\t%d\t%.4f\t%.4f\t%.4f\t%.5f\t%.5f\t%.5f\t%.3f",
					v, c, p, g.answers, steps, s["decode_us"], g.rate(), g.ms(), s["proposed"], s["verified"], 100*ratio(s["verified"], s["proposed"]), 100*ratio(s["verified"], steps), g.cost(), g.meanFirst(), speed(s["tokens"], s["total_us"]), float64(s["wall_us"])*1e-6, float64(g.peak)*.001)
				for _, t := range []int{ff, proj, s["d_attn"], s["d_head"], s["decode_us"] - ff - proj - s["d_attn"] - s["d_head"]} {
					fmt.Printf("\t%.5f", .001*ratio(t, steps))
				}
				fmt.Println()
			}
		}
	}
}

// Search timers include the prediction of the first token. Their
// denominator is the number of searches, never the decode step count.
// load_us and search_build_us are boot metadata, repeated in each log.
func parts(rows []sample) {
	fmt.Println("variant\topt\tpass\tsteps\tms_gate_up\tms_down\tms_qkv\tms_out\tms_attn\tms_head\tms_misc\tsearches\trescans\tms_proj_search\tms_rank_search\tms_gather_search\tms_tail_search\tbuild_s\tload_s")
	for _, v := range groupNames(rows) {
		for _, opt := range []string{"A", "D"} {
			for pass := 1; pass <= 4; pass++ {
				sub := selectRows(rows, v, opt, pass, 0)
				if len(sub) == 0 {
					continue
				}
				g := summarize(sub)
				s := g.s
				for _, r := range sub {
					for _, k := range []string{"load_us", "search_build_us"} {
						check(r.s[k] > 0 && r.s[k] == sub[0].s[k], "missing or inconsistent %s in %s", k, r.block)
					}
					for _, k := range []string{"search_n", "full_rescan", "search_proj_us", "search_rank_us", "search_gather_us", "search_tail_us", "d_ff", "d_down", "d_qkv", "d_out", "d_attn", "d_head", "d_misc"} {
						_, ok := r.s[k]
						check(ok, "missing %s in %s", k, r.block)
					}
				}
				fmt.Printf("%s\t%s\t%d\t%d", v, opt, pass, g.steps())
				for _, k := range []string{"d_ff", "d_down", "d_qkv", "d_out", "d_attn", "d_head", "d_misc"} {
					fmt.Printf("\t%.5f", .001*ratio(s[k], g.steps()))
				}
				fmt.Printf("\t%d\t%d", s["search_n"], s["full_rescan"])
				for _, k := range []string{"search_proj_us", "search_rank_us", "search_gather_us", "search_tail_us"} {
					if s["search_n"] == 0 {
						fmt.Print("\tNA")
					} else {
						fmt.Printf("\t%.5f", .001*ratio(s[k], s["search_n"]))
					}
				}
				fmt.Printf("\t%.6f\t%.6f\n", float64(sub[0].s["search_build_us"])*1e-6, float64(sub[0].s["load_us"])*1e-6)
			}
		}
	}
}

func main() {
	mode := flag.String("mode", "table", "table, parts, phases, prices, split, ceiling, perf, bus, mirror, clocks, sweep, rates, impact, handoff, overlap, stability, decision, pick, interaction, vs-<control>, confirm, questions, intervals, repetitions, details, windows, startup, gains, cadence")
	tk := flag.String("tokenizer", "", "optional Qwen tokenizer directory")
	flag.Parse()
	var tok *qwen.Tokenizer
	if *tk != "" {
		var err error
		tok, err = qwen.OpenTokenizer(*tk)
		if err != nil {
			panic(err)
		}
	}
	if *mode == "stability" {
		stability(flag.Args(), tok)
		return
	}
	rows := load(flag.Args(), tok)
	if control, ok := strings.CutPrefix(*mode, "vs-"); ok {
		decision(rows, control)
		return
	}
	switch *mode {
	case "cadence":
		cadence(rows)
	case "table":
		table(rows)
	case "parts":
		parts(rows)
	case "phases", "prices":
		phases(rows, *mode)
	case "split", "ceiling":
		budgetReport(rows, *mode)
	case "perf":
		widthReport(rows)
	case "bus":
		busReport(rows)
	case "mirror":
		mirrorReport(rows)
	case "clocks":
		clockReport(rows)
	case "sweep":
		sweepReport(rows)
	case "rates":
		rateReport(rows)
	case "impact":
		impactReport(rows)
	case "handoff":
		handoffReport(rows)
	case "overlap":
		overlapReport(rows)
	case "decision":
		decision(rows, "old")
	case "pick":
		pickReport(rows)
	case "interaction":
		interactionReport(rows)
	case "details":
		questionDetails(rows)
	case "confirm", "questions":
		reportTrial(rows, *mode == "questions")
	case "intervals":
		intervalReport(rows)
	case "repetitions":
		repetitions(rows)
	case "windows":
		windows(rows)
	case "startup":
		startupReport(rows)
	case "gains":
		gainsReport(rows)
	default:
		fmt.Fprintln(os.Stderr, "unknown report")
		os.Exit(2)
	}
}
