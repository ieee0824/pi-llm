package main

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
)

func check(ok bool, args ...any) {
	if !ok {
		panic(fmt.Sprint(args...))
	}
}
func num(s string) int                 { x, e := strconv.Atoi(s); must(e); return x }
func decimal(s string) float64         { x, e := strconv.ParseFloat(s, 64); must(e); return x }
func closeTo(a float64, b string) bool { return math.Abs(a-decimal(b)) < 0.000000501 }

type row map[string]string

func records(p string) []row {
	records, err := csv.NewReader(strings.NewReader(string(read(p)))).ReadAll()
	must(err)
	out := make([]row, len(records)-1)
	for i, r := range records[1:] {
		o := row{}
		for j, s := range r {
			o[records[0][j]] = s
		}
		out[i] = o
	}
	return out
}
func key(r row) string { return r["method"] + "/" + r["scope"] }
func recipe(profile string) string {
	s, _, _ := strings.Cut(profile, "/")
	if s == "w8-dual" {
		return "w8"
	}
	return s
}
func output(filename string, header ...string) func(...string) {
	buf := &strings.Builder{}
	w := csv.NewWriter(buf)
	must(w.Write(header))
	return func(cols ...string) {
		if len(cols) == 0 {
			w.Flush()
			must(w.Error())
			write(root+filename, buf.String())
			return
		}
		check(len(cols) == len(header), "incorrect row", cols)
		must(w.Write(cols))
	}
}

const results = checkout + "results/"

func audit() {
	q := map[string]row{}
	first := map[string]string{}
	for _, kind := range []string{"strict", "fit", "six"} {
		for _, r := range records(results + "pixel-dev-" + kind + "-quality.csv") {
			k := key(r)
			if prev := q[k]; prev != nil {
				check(same(prev, r), "quality archive conflict: ", k)
			}
			q[k] = r
		}
		for _, r := range records(results + "pixel-dev-" + strings.TrimPrefix(kind+"-", "strict-") + "strict.csv") {
			if r["doc"] == "0" {
				k := r["recipe"]
				check(first[k] == "" || first[k] == r["logits_sha256"], "reference conflict: ", k)
				first[k] = r["logits_sha256"]
			}
		}
	}
	quality := records(root + "quality.csv")
	seen := map[string]bool{}
	for _, r := range quality {
		k := key(r)
		check(!seen[k] && same(q[k], r), "different quality: ", k, r, q[k])
		seen[k] = true
	}
	check(len(seen) == 8*13, "quality rows: ", len(seen))
	fmt.Printf("Quality: %d rows match the archived references, including 8 aggregate score digests.\n", len(seen))
	base := decimal(q["fp32/all"]["nll"])
	save := output("decoder.csv", "version", "profile", "bytes", "trials", "min_ms", "median_ms", "max_ms", "positions_s", "agree", "common5", "hits", "nll", "delta_nll", "quality_screen")
	for _, pair := range [][2]string{{"wm-length", "33"}, {"wm-math", "44"}} {
		folder := results + pair[0] + "/"
		plan := map[string]row{}
		for _, r := range records(folder + "plan.csv") {
			check(r["doc"] == "0" && r["steps"] == "64" && r["rounds"] == "6" && r["model_sha256"] == digest(checkpoint+".safetensors") && r["metadata_sha256"] == digest(checkpoint+".json"), "plan mismatch ", pair)
			plan[r["profile"]] = r
		}
		check(len(plan) == 8, "incomplete plan")
		data := map[string][]int{}
		rounds := map[string]bool{}
		for _, r := range records(folder + "samples.csv") {
			p := r["profile"]
			s := plan[p]
			n := num(r["round"])
			check(s != nil && r["doc"] == s["doc"] && r["steps"] == s["steps"] && r["version"] == pair[1] && r["request_sha256"] == s["request_sha256"] && r["weight_bytes"] == s["weight_bytes"], "sample mismatch ", p)
			check(r["oracle"] == "true" && r["logits_sha256"] == first[recipe(p)] && first[recipe(p)] != "", "logits mismatch ", p)
			roundID := p + "/" + r["round"]
			check(n >= -1 && n <= 5 && !rounds[roundID], "unexpected round ", roundID)
			rounds[roundID] = true
			if n < 0 {
				continue
			}
			check(r["overflow"] == "0" && num(r["device_us"]) > 0, "counter issue ", p)
			data[p] = append(data[p], num(r["device_us"]))
		}
		check(len(rounds) == 8*7, "round count")
		sm := records(folder + "summary.csv")
		for _, r := range sm {
			p := r["profile"]
			a := data[p]
			check(len(a) == 6, "trial count ", p)
			delete(data, p)
			slices.Sort(a)
			us := float64(a[2]+a[3]) / 2
			lo, ms, hi := float64(a[0])/64000, us/64000, float64(a[5])/64000
			z := q[recipe(p)+"/all"]
			check(seen[key(z)] && r["logits_sha256"] == first[recipe(p)] && z["weight_bytes"] == r["bytes"] && r["bytes"] == plan[p]["weight_bytes"], "summary mismatch ", p)
			check(closeTo(ms, r["ms_step"]) && closeTo(lo, r["min_ms_step"]) && closeTo(hi, r["max_ms_step"]) && closeTo(1000/ms, r["steps_per_s"]), "timing mismatch ", p, ms, r["steps_per_s"], 1000/ms)
			delta := decimal(z["nll"]) - base
			ok := num(z["agree"])*100 >= 95*768 && delta <= 0.02
			save(pair[1], p, r["bytes"], "6", r["min_ms_step"], r["ms_step"], r["max_ms_step"], r["steps_per_s"], z["agree"], z["common5"], z["hits"], z["nll"], fmt.Sprintf("%.10f", delta), strconv.FormatBool(ok))
		}
		check(len(data) == 0 && len(sm) == 8, "summary count")
		fmt.Printf("v%s: 8 profiles, 8 warm-ups, 48 timed runs, 64 positions. Plans, device digests and summaries match.\n", pair[1])
	}
	save()
	greedy := map[string]row{}
	for _, r := range records(root + "greedy.csv") {
		greedy[r["recipe"]] = r
	}
	for _, r := range records(results + "pixel-greedy-dev.csv") {
		check(same(greedy[r["recipe"]], r), "greedy reference ", r["recipe"])
	}
	trials := records(results + "pi-v33-greedy-dev.csv")
	check(len(trials) == 5 && len(greedy) == 3, "greedy count")
	for _, r := range trials {
		p := r["profile"]
		g := greedy[recipe(p)]
		check(g["known"] == r["known"] && g["steps"] == r["steps"] && r["steps"] == "32" && r["generated"] == "32" && r["weight_bytes"] == g["bytes"] && r["logits_sha256"] == g["logits_sha256"], "greedy device: ", p)
		fmt.Printf("v33 %s, greedy 32, %.3f token/s (one run)\n", p, 32000000/decimal(r["device_us"]))
	}
}
func same(a, b row) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || v != w {
			return false
		}
	}
	return true
}
func main() {
	if len(os.Args) != 2 {
		panic("expected prepare, audit, or trees")
	}
	switch os.Args[1] {
	case "prepare":
		prepare()
	case "audit":
		audit()
	case "trees":
		trees()
	default:
		panic(os.Args[1])
	}
}
