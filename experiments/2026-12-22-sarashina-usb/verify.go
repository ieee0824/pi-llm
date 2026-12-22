// Recompute device timings and compare every returned ID to the two
// independent references. Run from the root of pi-llm. No device access.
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

const here = "experiments/2026-12-22-sarashina-usb/"
const prior = "experiments/2026-12-22-sarashina-zero/"

type response struct {
	prompt, input, text string
	mac, arm, pi        []string
	times               []uint64
	stats, wall         map[string]string
	macBest             []float64
	maxErr              float64
}

func must(e error) {
	if e != nil {
		panic(e)
	}
}
func check(b bool, why string) {
	if !b {
		panic(why)
	}
}
func uint(s string) uint64 { v, e := strconv.ParseUint(s, 10, 64); must(e); return v }
func score(h string) float64 {
	v, e := strconv.ParseUint(h, 16, 32)
	must(e)
	return float64(math.Float32frombits(uint32(v)))
}
func lines(name string) []string {
	b, e := os.ReadFile(name)
	must(e)
	return strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n")
}
func fields(a []string) map[string]string {
	out := map[string]string{}
	for _, kv := range a {
		k, v, ok := strings.Cut(kv, "=")
		if ok {
			out[k] = v
		}
	}
	return out
}
func ref(path string) response {
	var r response
	for _, l := range lines(path) {
		f := strings.Fields(l)
		switch {
		case strings.HasPrefix(l, "MAC INPUT "):
			r.input = strings.TrimSuffix(strings.TrimPrefix(l, "MAC INPUT ["), "]")
		case strings.HasPrefix(l, "MAC TOKEN "):
			r.mac = append(r.mac, f[3])
			r.macBest = append(r.macBest, score(f[4]))
		case strings.HasPrefix(l, "MAC TEXT "):
			r.text = strings.TrimPrefix(l, "MAC TEXT ")
		case strings.HasPrefix(l, "REQUEST "):
			_, p, ok := strings.Cut(l, "prompt=")
			check(ok, "prompt")
			v, e := strconv.Unquote(p)
			must(e)
			r.prompt = v
		case strings.HasPrefix(l, "QEMU ") && len(f) > 2 && f[2] == "TOKEN":
			r.arm = append(r.arm, strings.Join(f[3:8], " "))
		}
	}
	check(r.prompt != "" && len(r.mac) == 6 && len(r.arm) == 6, "reference")
	return r
}

func main() {
	refs := []response{ref(prior + "development.log"), ref(prior + "confirm.log"), ref(here + "reference-third.log")}
	index := -1
	var r *response
	var nText, nInputs, nDone int
	var overall map[string]string
	for _, l := range lines(here + "pi.log") {
		a := strings.Fields(l)
		if len(a) == 0 {
			continue
		}
		switch a[0] {
		case "REQUEST":
			index++
			check(index < len(refs) && nDone == index && nInputs == index && nText == index, "request sequence")
			r = &refs[index]
			check(l == fmt.Sprintf("REQUEST %d %q", index+1, r.prompt), l)
		case "INPUT":
			check(strings.TrimPrefix(l, "INPUT ") == r.input, l)
			nInputs++
		case "TOKEN":
			check(len(a) == 7 && uint(a[1]) == uint64(len(r.pi)+1), l)
			r.maxErr = math.Max(r.maxErr, math.Abs(score(a[3])-r.macBest[len(r.pi)]))
			r.pi = append(r.pi, strings.Join(a[1:6], " "))
			r.times = append(r.times, uint(a[6]))
		case "TEXT":
			check(strings.TrimPrefix(l, "TEXT ") == r.text, l)
			nText++
		case "STATS":
			check(r.stats == nil, "duplicate STATS")
			r.stats = fields(a[1:])
		case "[done]":
			check(r.stats != nil && nDone == index, "out of order completion")
			nDone++
		case "RESULT":
			check(r.wall == nil && nDone == index+1, "unexpected RESULT")
			r.wall = fields(a[1:])
		case "OVERALL":
			check(overall == nil && nDone == 3, "unexpected OVERALL")
			overall = fields(a[1:])
		case "ERROR":
			panic(l)
		}
	}
	check(index == 2 && nText == 3 && nInputs == 3 && nDone == 3 && overall != nil, "incomplete trace")
	w := csv.NewWriter(os.Stdout)
	must(w.Write(strings.Fields("question prompt output input_tokens generated_tokens mac_ids qemu_top2_bits max_selected_logit_diff first_s decode_s total_s wall_s decode_tok_s arm_start_hz arm_end_hz idle_hz temp_mc flags load_us")))
	var duration, steps uint64
	var all []uint64
	for i, r := range refs {
		check(len(r.pi) == 6, "token count")
		match, bits := 0, 0
		for j, s := range r.pi {
			if strings.Fields(s)[1] == r.mac[j] {
				match++
			}
			if s == r.arm[j] {
				bits++
			}
			if j > 0 {
				check(r.times[j] > r.times[j-1], "timer")
			}
		}
		first, total := r.times[0], r.times[len(r.times)-1]
		decode := total - first
		check(uint(r.stats["first_us"]) == first && uint(r.stats["total_us"]) == total && uint(r.stats["decode_us"]) == decode && uint(r.stats["tokens"]) == 6, "stats")
		for _, key := range []string{"tokens", "first_us", "decode_us", "total_us"} {
			check(r.wall[key] == r.stats[key], "RESULT mismatch: "+key)
		}
		check(r.wall["tok_s"] == fmt.Sprintf("%.5f", 5e6/float64(decode)), "reported rate")
		check(r.stats["eos"] == "0" && r.stats["load_us"] == refs[0].stats["load_us"], "EOS or reload")
		all = append(all, intervals(r.times)...)
		steps += uint64(len(r.times) - 1)
		duration += decode
		row := []string{strconv.Itoa(i + 1), r.prompt, r.text, strconv.Itoa(len(strings.Fields(r.input))), strconv.Itoa(len(r.pi)), strconv.Itoa(match), strconv.Itoa(bits), fmt.Sprintf("%.6f", r.maxErr)}
		for _, v := range []uint64{first, decode, total, uint(r.wall["wall_us"])} {
			row = append(row, fmt.Sprintf("%.6f", float64(v)/1e6))
		}
		row = append(row, fmt.Sprintf("%.6f", 5e6/float64(decode)))
		for _, key := range []string{"run_arm", "end_arm", "idle_arm", "temp_mc", "flags", "load_us"} {
			row = append(row, r.stats[key])
		}
		must(w.Write(row))
		fmt.Fprintf(os.Stderr, "question=%d matched=%d/6 bits=%d/6 decode_intervals_us=%v\n", i+1, match, bits, intervals(r.times))
		check(match == 6 && bits == 6, "Mac IDs or QEMU top-2 mismatch")
	}
	w.Flush()
	must(w.Error())
	rate := 1e6 * float64(steps) / float64(duration)
	check(uint(overall["decode_tokens"]) == steps && uint(overall["decode_us"]) == duration && overall["tok_s"] == fmt.Sprintf("%.6f", rate), "overall")
	fmt.Fprintf(os.Stderr, "weighted tokens/s = %d / %.6f = %.6f\n", steps, float64(duration)/1e6, rate)
	slices.Sort(all)
	fmt.Fprintf(os.Stderr, "intervals=%d min_us=%d median_us=%d max_us=%d mean_s=%.6f\n", len(all), all[0], all[len(all)/2], all[len(all)-1], 1/rate)
	if len(os.Args) == 2 {
		arrivals(os.Args[1], refs[2])
	}
}

// Exploratory host observation, not part of the Pi timer measurement.
// Only request 3 has this log. Each group is LAYER 6, 12, 18, 24, TOKEN.
func arrivals(name string, r response) {
	f, e := os.Open(name)
	must(e)
	defer f.Close()
	rows, e := csv.NewReader(f).ReadAll()
	must(e)
	check(len(rows) == 1+5*len(r.pi) && strings.Join(rows[0], ",") == "host_us,event,a,b", "incomplete arrivals")
	var previous, tailSum, totalSum, maxDiff uint64
	for i := range r.pi {
		group := rows[1+i*5 : 1+(i+1)*5]
		start := previous
		for j, a := range group {
			check(uint(a[0]) > previous, "arrival timestamp")
			previous = uint(a[0])
			if j < 4 {
				check(a[1] == "LAYER" && int(uint(a[2])) == len(strings.Fields(r.input))+i && int(uint(a[3])) == (j+1)*6, "layer arrival")
			} else {
				check(a[1] == "TOKEN" && int(uint(a[2])) == i+1 && a[3] == r.mac[i], "token arrival")
			}
		}
		if i == 0 {
			continue // separate prefill from single-token decode
		}
		tail, total := previous-uint(group[3][0]), previous-start
		piTime := r.times[i] - r.times[i-1]
		maxDiff = max(maxDiff, max(total, piTime)-min(total, piTime))
		tailSum += tail
		totalSum += total
		fmt.Fprintf(os.Stderr, "host_question=3 token_index=%d through_layer24_us=%d after_layer24_us=%d interval_us=%d\n", i+1, total-tail, tail, total)
	}
	fmt.Fprintf(os.Stderr, "host_question=3 mean_after_layer24_s=%.4f fraction=%.4f max_interval_diff_vs_pi_us=%d\n", float64(tailSum)/1e6/float64(len(r.pi)-1), float64(tailSum)/float64(totalSum), maxDiff)
}

func intervals(times []uint64) []uint64 {
	d := slices.Clone(times[1:])
	for i := range d {
		d[i] -= times[i]
	}
	return d
}
