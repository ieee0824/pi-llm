// Replay the serial output from TestDevKVFast. Neither a model nor QEMU is
// required for analysis. See the adjacent lab note for the case numbers.
package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

func check(ok bool, format string, args ...any) {
	if !ok {
		panic(fmt.Sprintf(format, args...))
	}
}

func number(s string) int64 {
	x, err := strconv.ParseInt(s, 10, 64)
	check(err == nil, "bad number %q", s)
	return x
}

type row map[string]int64

func fields(words []string) row {
	r := row{}
	for _, w := range words {
		name, v, ok := strings.Cut(w, "=")
		_, exists := r[name]
		check(ok && !exists && name != "", "bad measurement %q", w)
		r[name] = number(v)
	}
	return r
}

func (r row) get(k string) int64 {
	v, ok := r[k]
	check(ok, "missing %s: %v", k, r)
	return v
}

type sweep struct {
	image   string
	virtual bool
	board   bool
	pad     int64
}

func scan(path string, visit func(string, []string)) sweep {
	f, err := os.Open(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	var log sweep
	var pass, layout bool
	for sc.Scan() {
		line := sc.Text()
		w := strings.Fields(line)
		if len(w) == 0 {
			continue
		}
		switch w[0] {
		case "QEMU":
			if strings.HasPrefix(line, "QEMU ready") {
				check(log.image == "" && len(w) >= 5 && strings.HasPrefix(w[2], "image=") && strings.Contains(line, "model=96b9bf49 layout=q4x16"), "wrong model or duplicate boot")
				log.image = strings.TrimPrefix(w[2], "image=")
			}
		case "BOARD":
			check(log.image == "" && !layout && len(w) == 7 && w[1] == "ready" && strings.HasPrefix(w[2], "image=") && strings.HasSuffix(line, "model=96b9bf49 layout=q4x16 mode=Y crc=e6d9b407"), "wrong Pi image or layout")
			log.image = strings.TrimPrefix(w[2], "image=")
			log.board, layout = true, true
		case "PADDING":
			n := fields(w[1:]).get("bytes")
			check(log.pad == 0 && n >= 128 && n < 1024 && n%128 == 0, "unexpected offset")
			log.pad = n
		case "ICOUNT":
			check(!log.virtual && fields(w[1:]).get("virtual_ns_per_instruction") == 16, "invalid clock")
			log.virtual = true
		case "FAIL":
			panic("failed run: " + path)
		case "PASS":
			pass = true
		}
		if strings.HasPrefix(line, "Macで配置済み") {
			check(!layout && strings.HasSuffix(line, "crc=e6d9b407"), "wrong layout")
			layout = true
		}
		visit(line, w)
	}
	if err := sc.Err(); err != nil {
		panic(err)
	}
	check(pass && len(log.image) == 8 && layout && (!log.board || !log.virtual && log.pad == 0), "incomplete log or unknown layout: %s", path)
	return log
}

func median(s []float64) float64 {
	v := slices.Sorted(slices.Values(s))
	return (v[(len(v)-1)/2] + v[len(v)/2]) / 2
}

type block struct {
	kind                 string
	end, n, width, timed int64
	// Every rep has each case once, rotating which one goes first.
	order []int64
	data  map[int64][]row
	crc   int64
}

type trial struct {
	sweep
	groups []*block
}

func readLayer(path string) trial {
	var t trial
	var g *block
	done := false
	t.sweep = scan(path, func(_ string, w []string) {
		var k string
		switch w[0] {
		case "[done]":
			check(!done, "duplicate terminator")
			done = true
			return
		case "ERROR":
			panic(strings.Join(w, " "))
		case "KVREAD":
			k = "mode"
		case "KVFAST":
			k = "case"
		default:
			return
		}
		r := fields(w[1:])
		rep, id := r.get("rep"), r.get(k)
		check(!done && r.get("us") > 0 && rep >= 0 && id >= 0 && r.get("end") > 0, "bad trial %v", r)
		if w[0] == "KVFAST" {
			sum := int64(0)
			for _, col := range []string{"put", "zero", "poll", "qk", "sm", "pv"} {
				val := r.get(col)
				check(val >= 0, "negative phase time")
				sum += val
			}
			check(r.get("n") > 0 && r["n"] <= 16 && r["n"] <= r["end"] && r["end"] <= 2048, "bad shape")
			check(sum <= r["us"] && (r.get("timed") == 0 && sum == 0 || r["timed"] == 1 && sum > 0), "invalid phase coverage")
			check(r.get("crc") >= 0 && r["crc"] <= 0xffffffff, "bad crc")
		} else {
			check(r.get("width") == 84 || r["width"] == 74, "invalid row width")
		}
		if g == nil || g.kind != w[0] || g.width != r["width"] || g.end != r["end"] || g.n != r["n"] || g.timed != r["timed"] {
			g = &block{kind: w[0], end: r["end"], n: r["n"], width: r["width"], timed: r["timed"], data: map[int64][]row{}, crc: r["crc"]}
			t.groups = append(t.groups, g)
		}
		check(r["crc"] == g.crc && len(g.data[id]) == int(rep), "output changed or repeated trial: %v", r)
		g.order = append(g.order, id)
		g.data[id] = append(g.data[id], r)
	})
	check(done && len(t.groups) >= 3 && t.groups[0].width == 84 && t.groups[1].width == 74, "incomplete benchmark")
	// Do not accept a balanced but incomplete subset of a sweep.
	ends, ns, timed, cases := []int64{2047}, []int64{1, 16}, int64(1), 6
	switch len(t.groups) {
	case 5: // smoke
		ends, ns = []int64{129}, []int64{1, 3, 16}
	case 4: // development sweep or final phase breakdown
		if len(t.groups[2].data) == 2 {
			cases = 2
		}
	case 14: // held-out comparison without inner timers
		ends, timed, cases = []int64{16, 129, 513, 1025, 2047, 2048}, 0, 2
	default:
		panic("unexpected number of benchmark groups")
	}
	for i, g := range t.groups {
		size := len(g.data)
		reps := 6
		if i >= 2 {
			j := i - 2
			check(g.kind == "KVFAST" && g.end == ends[j/len(ns)] && g.n == ns[j%len(ns)] && g.timed == timed && size == cases, "wrong or missing layer configuration")
			if len(t.groups) == 5 {
				reps = 1
			}
			if cases == 2 {
				check(len(g.data[1]) == reps, "missing fast results")
			}
			if i > 2 {
				check(slices.Equal(g.order, t.groups[2].order), "case order changed")
			}
		}
		check(size >= 2 && g.order[0] == 0 && len(g.order) == size*reps, "bad rotation size: %s %d %d %v", path, g.end, g.n, g.order)
		if i < 2 {
			check(size == 3 && g.end == 2047 && slices.Equal(g.order[:3], []int64{0, 1, 2}), "decode cases")
		}
		for j, c := range g.order {
			check(c == g.order[(j/size+j%size)%size] && len(g.data[c]) == reps, "unpaired case %d", c)
		}
	}
	return t
}

func (g *block) paired(id int64, key string) []float64 {
	var ratios []float64
	for i, x := range g.data[id] {
		check(x.get(key) > 0, "missing timer %s", key)
		ratios = append(ratios, float64(g.data[0][i].get(key))/float64(x[key]))
	}
	return ratios
}

func describe(ratios []float64) string {
	return fmt.Sprintf("%.4f %.4f %.4f %+.2f", slices.Min(ratios), median(ratios), slices.Max(ratios), 100*(1-1/median(ratios)))
}

func reportLayer(path string) {
	t := readLayer(path)
	unit, div := "ms", 1000.
	if t.virtual {
		unit, div = "M_instr", 16000.
	}
	fmt.Printf("%s image=%s units=%s. Positive saved_pct means faster. Ratios are paired by repetition.\n", filepath.Base(path), t.image, unit)
	fmt.Println("rows end new width timed case reps min median max ratio_min ratio_median ratio_max saved_pct qk_incl softmax pv_incl append zero poll crc")
	for _, g := range t.groups {
		for _, id := range g.order[:len(g.data)] {
			r := g.data[id]
			x := make([]float64, len(r))
			for i, p := range r {
				x[i] = float64(p["us"]) / div
			}
			fmt.Printf("%s %d %d %d %d %d %d %.4f %.4f %.4f %s", g.kind, g.end, g.n, g.width, g.timed, id, len(r), slices.Min(x), median(x), slices.Max(x), describe(g.paired(id, "us")))
			if g.timed == 1 {
				for _, k := range []string{"qk", "sm", "pv", "put", "zero", "poll"} {
					for i, p := range r {
						x[i] = float64(p.get(k)) / div
					}
					fmt.Printf(" %.4f", median(x))
				}
			} else {
				fmt.Print(" - - - - - -")
			}
			fmt.Printf(" %d\n", g.crc)
		}
	}
}

// Repeated boots on the same input measure variability, not generalization.
// Preserve the first boot and each additional boot in the detailed report.
func combine(paths []string) {
	check(len(paths) > 0, "missing run")
	ref := readLayer(paths[0])
	trials := []trial{ref}
	for _, path := range paths[1:] {
		t := readLayer(path)
		check(ref.sweep == t.sweep && len(ref.groups) == len(t.groups), "incompatible runs")
		trials = append(trials, t)
	}
	div := 1000.
	unit := "ms"
	if ref.virtual {
		div, unit = 16000., "M_instr"
	}
	fmt.Printf("end new width case pairs ratio_min ratio_median ratio_max saved_pct base_%s fast_%s\n", unit, unit)
	for i, g := range ref.groups {
		for _, id := range g.order[1:len(g.data)] {
			var ratios, base, fast []float64
			for _, t := range trials {
				p := t.groups[i]
				check(p.end == g.end && p.n == g.n && p.width == g.width && p.timed == g.timed && p.crc == g.crc && slices.Equal(g.order, p.order), "different inputs, output or order")
				ratios = append(ratios, p.paired(id, "us")...)
				for j, m := range p.data[id] {
					base = append(base, float64(p.data[0][j]["us"])/div)
					fast = append(fast, float64(m["us"])/div)
				}
			}
			fmt.Printf("%d %d %d %d %d %s %.4f %.4f\n", g.end, g.n, g.width, id, len(ratios), describe(ratios), median(base), median(fast))
		}
	}
}

// "qk" and "pv" include the corresponding row decoding. Do not add the
// standalone read measurements to them. The totals have no inner timers.
func phases(paths []string) {
	check(len(paths) > 0, "no phase data")
	runs := make([]trial, 0, len(paths))
	for _, path := range paths {
		t := readLayer(path)
		check(!t.virtual && len(t.groups) == 4 && len(t.groups[2].data) == 2, "expected a timed comparison")
		if len(runs) > 0 {
			check(t.sweep == runs[0].sweep, "different image")
		}
		runs = append(runs, t)
	}
	fmt.Println("phase new pairs base_ms fast_ms ratio_min ratio_median ratio_max saved_pct")
	for i, g := range runs[0].groups {
		cols := []string{"us"}
		id := int64(2)
		if i >= 2 {
			cols = []string{"qk", "sm", "pv", "us"}
			id = 1
		}
		for _, key := range cols {
			var a, b, r []float64
			for _, t := range runs {
				group := t.groups[i]
				check(group.crc == g.crc, "different output bits")
				for j, item := range group.data[0] {
					a = append(a, float64(item.get(key))/1000)
					b = append(b, float64(group.data[id][j].get(key))/1000)
				}
				r = append(r, group.paired(id, key)...)
			}
			label := key
			if i < 2 {
				label = []string{"readK", "readV"}[i]
			}
			fmt.Printf("%s %d %d %.4f %.4f %s\n", label, g.n, len(a), median(a), median(b), describe(r))
		}
	}
}

// Changing the link address can move a hot backwards branch across a
// QEMU target page. Treat the layout (not a single repetition) as a unit.
func layouts(paths []string) {
	check(len(paths) == 8, "need 8 layout logs, in ascending order")
	var ref trial
	images := map[string]bool{}
	var samples [2][]float64
	fmt.Println("pad_bytes image new pairs median_base_ms median_fast_ms ratio_min ratio_median ratio_max saved_pct")
	for i, path := range paths {
		t := readLayer(path)
		check(!t.virtual && t.pad == int64(128*i) && !images[t.image] && len(t.groups) == 14, "missing, duplicated, or incompatible layout")
		images[t.image] = true
		if i == 0 {
			ref = t
		}
		for j, g := range t.groups {
			r := ref.groups[j]
			check(g.crc == r.crc && g.n == r.n && g.end == r.end && g.width == r.width && slices.Equal(g.order, r.order), "output changed between layouts")
			if g.kind != "KVFAST" || g.end != 2047 {
				continue
			}
			var x, y []float64
			for j, p := range g.data[0] {
				x = append(x, float64(p.get("us"))/1000)
				y = append(y, float64(g.data[1][j].get("us"))/1000)
			}
			paired := g.paired(1, "us")
			fmt.Printf("%d %s %d %d %.4f %.4f %s\n", t.pad, t.image, g.n, len(paired), median(x), median(y), describe(paired))
			k := g.n / 16
			samples[k] = append(samples[k], median(paired))
		}
	}
	for k, set := range samples {
		check(len(set) == 8, "incomplete layout sweep")
		fmt.Printf("layout_medians new=%d count=%d %s\n", []int{1, 16}[k], len(set), describe(set))
	}
}

func main() {
	args := os.Args[1:]
	switch {
	case len(args) == 3 && args[0] == "window":
		reportWindow(args[1], args[2])
	case len(args) >= 2 && args[0] == "window-profile":
		reportWindowProfile(args[1:])
	case len(args) >= 2 && args[0] == "layer":
		for _, path := range args[1:] {
			reportLayer(path)
		}
	case len(args) >= 2 && args[0] == "layouts":
		layouts(args[1:])
	case len(args) >= 2 && args[0] == "phases":
		phases(args[1:])
	case len(args) >= 2 && args[0] == "combine":
		combine(args[1:])
	case len(args) >= 2 && args[0] == "variants":
		variantComparison(args[1:])
	case len(args) == 3 && (args[0] == "spread-layer" || args[0] == "spread-pair"):
		stability(args[1], args[2], args[0] == "spread-pair")
	case len(args) == 3 && args[0] == "platforms":
		checkPlatforms(args[1], args[2])
	case len(args) == 2 && args[0] == "host":
		host(args[1])
	case len(args) == 2 && args[0] == "audit":
		img, trials := sequence(args[1])
		fmt.Printf("QEMU F image=%s. Guest timers in seconds, clock skew in percent.\n", img)
		fmt.Println("name input reused first_s first_attn_s following decode_s decode_attn_s wall_skew_pct")
		for _, q := range trials {
			var dt, at int64
			for _, s := range q.steps[1:] {
				dt += s.elapsed
				at += s.attention
			}
			fmt.Printf("%s %d %d %.6f %.6f %d %.6f %.6f %.5f\n", q.tag, q.n, q.reused, float64(q.steps[0].elapsed)/1e6, float64(q.steps[0].attention)/1e6, len(q.steps)-1, float64(dt)/1e6, float64(at)/1e6, 100*q.skew)
		}
	case len(args) == 2 && (args[0] == "pair" || args[0] == "pair-smoke"):
		reportPaired(args[1], args[0] == "pair-smoke")
	case len(args) == 2 && (args[0] == "triple" || args[0] == "triple-smoke"):
		reportTriples(args[1], args[0] == "triple-smoke")
	case len(args) == 3 && args[0] == "sequence":
		reportSequence(args[1], args[2])
	default:
		fmt.Fprintln(os.Stderr, "use window old.log pi.log | window-profile old.log pi.log | triple board-triple.log | triple-smoke smoke.log | spread-layer sim.log pi.log | spread-pair sim.log pi.log | variants dev.log ... | platforms sim.log pi.log | host samples.txt | layer run.log ... | layouts check.log pad128.log ... | phases stages.log ... | combine repeat1.log repeat2.log ... | audit control.log | sequence control.log candidate.log | pair pair.log")
		os.Exit(2)
	}
}
