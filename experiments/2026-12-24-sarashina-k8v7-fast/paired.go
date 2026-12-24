package main

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// A single image on the Pi or QEMU switches only its attention implementation.
// A is the original routine, B the locked candidate. Validate the route
// acknowledgment, prefix length, order and both logits for every request.
type pair struct {
	order string
	a, b  query
}

func paired(path string, smoke bool) (string, []pair) {
	image, pairs, _ := readPairs(path, smoke)
	return image, pairs
}

func readPairs(path string, smoke bool) (string, []pair, []query) {
	n, maxOut, count := 2040, 8, 6
	var plan []shape
	var routes []string
	if smoke {
		n, maxOut, count = 8, 2, 1
	} else {
		for _, length := range []int{511, 1023, 1535} {
			plan = append(plan, shape{fmt.Sprintf("grow%d", length), length, 1})
		}
	}
	routes = append(routes, "B")
	prime := len(plan)
	plan = append(plan, shape{"prime", n, maxOut}, shape{"warmA", n, maxOut}, shape{"warmB", n, maxOut})
	routes = append(routes, "A", "B")
	var checks []bool
	var seen []string
	index, attempt := 1, 0
	requests := 0
	scan(path, func(_ string, w []string) {
		switch w[0] {
		case "KVROUTE":
			check(len(w) == 2 && (w[1] == "A" || w[1] == "B"), "unknown route")
			seen = append(seen, w[1])
		case "TRIAL":
			check(len(seen) == max(1, requests-prime+1), "missing or unexpected route acknowledgement")
			requests++
		case "PAIRED":
			tag := fmt.Sprintf("pair%d.%d", index, attempt)
			check(index <= count && attempt < 3 && len(w) == 3 && w[1] == tag && (w[2] == "ok" || w[2] == "clock"), "wrong pairing")
			order := []string{"A", "B"}
			if index%2 == 0 {
				order[0], order[1] = order[1], order[0]
			}
			routes = append(routes, order...)
			for _, key := range order {
				plan = append(plan, shape{tag + key, n, maxOut})
			}
			check(requests == len(plan), "incomplete pair")
			checks = append(checks, w[2] == "ok")
			if w[2] == "ok" {
				index++
				attempt = 0
			} else {
				attempt++
			}
		}
	})
	check(index == count+1 && attempt == 0 && slices.Equal(seen, routes), "wrong order or incomplete paired run")
	image, queries := readSequence(path, plan, false)
	for i := prime + 1; i < len(queries); i++ {
		check(queries[i].reused == n-1 && len(queries[i].steps) >= 2 && samePredictions(queries[prime], queries[i]), "prediction / prefix changed on %s", queries[i].tag)
	}
	var pairs []pair
	for i, ok := range checks {
		first := prime + 3 + 2*i
		a, b := queries[first], queries[first+1]
		check((smoke || a.board || (a.skew <= .01 && b.skew <= .01)) == ok, "wrong clock filter")
		if !ok {
			continue
		}
		order := "AB"
		if strings.HasSuffix(a.tag, "B") {
			order = "BA"
			a, b = b, a
		}
		pairs = append(pairs, pair{order, a, b})
	}
	check(len(pairs) == count, "unmatched pair")
	return image, pairs, queries[:prime+1]
}

// These are first responses to four increasingly long prompts. Replayed
// tail tokens and the output projections count towards setup time. Do not
// label their sum as the latency of a single 2,040-token request.
func prefillSummary(route string, prompts []query) {
	fmt.Printf("Setup with %s (excluded): input reused fresh first_s attention_s rest_s attention_pct\n", route)
	var total, att float64
	for _, p := range prompts {
		step := p.steps[0]
		t, a := float64(step.elapsed)/1e6, float64(step.attention)/1e6
		fmt.Printf("%d %d %d %.6f %.6f %.6f %.2f\n", p.n, p.reused, p.n-p.reused, t, a, t-a, 100*a/t)
		total += t
		att += a
	}
	fmt.Printf("Sum of first-response times: %.6f s, attention %.6f s (%.2f%%).\n", total, att, 100*att/total)
}

func duration(r query) (float64, float64) {
	var t, a int64
	for _, s := range r.steps[1:] {
		t += s.elapsed
		a += s.attention
	}
	return float64(t) / 1e6, float64(a) / 1e6
}

// A boundary between AB and BA has two consecutive calls of B. Likewise
// BA then AB gives two A's. Exclude boundaries with an intervening retry.
func adjacentDifferences(pairs []pair) []float64 {
	var gaps []float64
	for i := 1; i < len(pairs); i++ {
		prev, next := pairs[i-1], pairs[i]
		if !strings.HasSuffix(next.a.tag, ".0A") {
			continue
		}
		a, b := prev.b, next.b
		if prev.order == "BA" {
			a, b = prev.a, next.a
		}
		x, _ := duration(a)
		y, _ := duration(b)
		gaps = append(gaps, 200*math.Abs(x-y)/(x+y))
	}
	return gaps
}

func reportPaired(path string, smoke bool) {
	img, pairs, setup := readPairs(path, smoke)
	platform := "QEMU F"
	if pairs[0].a.board {
		platform = "Pi Zero W Y"
	}
	fmt.Printf("%s image=%s, A=reference B=fast, matched predictions, IDs, score bits and text. One image and one prefix. No warm-ups in these times.\n", platform, img)
	if !smoke {
		prefillSummary("B", setup)
	}
	fmt.Println("rep order following old_s fast_s gain_x old_att_s fast_att_s old_other_s fast_other_s old_total_s fast_total_s max_clock_skew_pct")
	var ratios, temperatures []float64
	var byOrder [2][]float64
	var ot, nt, oa, na float64
	var predictions, wins int
	for i, p := range pairs {
		x, u := duration(p.a)
		y, v := duration(p.b)
		n := len(p.a.steps) - 1
		fmt.Printf("%d %s %d %.6f %.6f %.5f %.6f %.6f %.6f %.6f %.6f %.6f %.5f\n", i+1, p.order, n, x, y, x/y, u, v, x-u, y-v, x+float64(p.a.steps[0].elapsed)/1e6, y+float64(p.b.steps[0].elapsed)/1e6, 100*max(p.a.skew, p.b.skew))
		ratios = append(ratios, x/y)
		byOrder[i%2] = append(byOrder[i%2], x/y)
		if p.a.board {
			temperatures = append(temperatures, float64(p.a.temp)/1e3, float64(p.b.temp)/1e3)
		}
		if y < x {
			wins++
		}
		ot += x
		nt += y
		oa += u
		na += v
		predictions += n
	}
	fmt.Printf("following=%d faster=%d/%d min_x median_x max_x saved_pct %s\n", predictions, wins, len(pairs), describe(ratios))
	if gaps := adjacentDifferences(pairs); len(gaps) > 0 {
		fmt.Printf("Same method back to back, absolute relative differences (%%): %.5f median=%.5f max=%.5f\n", gaps, median(gaps), slices.Max(gaps))
	}
	if !smoke {
		fmt.Printf("Median ratio by order: AB=%.5f BA=%.5f\n", median(byOrder[0]), median(byOrder[1]))
	}
	if len(temperatures) > 0 {
		fmt.Printf("Temperature after timed prompts: %.3f to %.3f deg C. ARM run/end 1 GHz, idle 700 MHz, V3D 300 MHz (+/-0.1%%).\n", slices.Min(temperatures), slices.Max(temperatures))
	}
	if pairs[0].a.cpuS > 0 {
		fmt.Println("Whole request (including the first token) | rep old_wall_s fast_wall_s old_cpu_s fast_cpu_s old_core_equiv fast_core_equiv wall_x cpu_x")
		var ratios, process []float64
		for i, p := range pairs {
			a, b := p.a, p.b
			ratios = append(ratios, a.wallS/b.wallS)
			process = append(process, a.cpuS/b.cpuS)
			fmt.Printf("%d %.5f %.5f %.2f %.2f %.5f %.5f %.5f %.5f\n", i+1, a.wallS, b.wallS, a.cpuS, b.cpuS, a.cpuS/a.wallS, b.cpuS/b.wallS, a.wallS/b.wallS, a.cpuS/b.cpuS)
		}
		fmt.Printf("Whole-request median gains: wall %.5fx, process CPU %.5fx. Process CPU includes auxiliary threads.\n", median(ratios), median(process))
	}
	f := float64(predictions)
	fmt.Printf("Pooled continuation: tok/s %.5f -> %.5f, gain %.5fx. Per token (ms): total %.3f -> %.3f, attention %.3f -> %.3f, rest %.3f -> %.3f.\n", f/ot, f/nt, ot/nt, 1e3*ot/f, 1e3*nt/f, 1e3*oa/f, 1e3*na/f, 1e3*(ot-oa)/f, 1e3*(nt-na)/f)
}
