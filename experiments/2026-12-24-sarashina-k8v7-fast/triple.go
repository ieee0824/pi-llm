package main

import (
	"fmt"
	"slices"
)

// The Pi-specific confirmation is independent of the original two-way
// experiment. A is generic, B scalar, C uses ARM1176 short-vector VFP.
// A round is one permutation, with the same prefix and one observation
// per implementation. The leading output is timed but not part of decode.
type round struct {
	order string
	runs  [3]query
}

func readTriples(path string, smoke bool) (string, []round, []query) {
	n, limit := 2040, 8
	orders := []string{"ABC", "CBA", "BCA", "ACB", "CAB", "BAC"}
	var plan []shape
	if smoke {
		n, limit, orders = 8, 2, orders[:1]
	} else {
		for _, size := range []int{511, 1023, 1535} {
			plan = append(plan, shape{fmt.Sprintf("grow%d", size), size, 1})
		}
	}
	prime := len(plan)
	plan = append(plan, shape{"prime", n, limit})
	want := []string{"C"}
	add := func(tag, order string) {
		for _, code := range order {
			want = append(want, string(code))
			plan = append(plan, shape{tag + string(code), n, limit})
		}
	}
	add("warm", "ABC")
	for i, order := range orders {
		add(fmt.Sprintf("triple%d", i+1), order)
	}
	var seen []string
	num, rounds := 0, 0
	scan(path, func(line string, w []string) {
		switch w[0] {
		case "KVROUTE":
			check(len(w) == 2, "bad route")
			seen = append(seen, w[1])
		case "TRIAL":
			check(len(seen) == max(1, num-prime+1), "wrong acknowledgement count")
			num++
		case "TRIPLE":
			check(rounds < len(orders) && line == fmt.Sprintf("TRIPLE %d %s", rounds+1, orders[rounds]) && num == prime+4+3*(rounds+1), "bad round")
			rounds++
		}
	})
	check(rounds == len(orders) && slices.Equal(seen, want), "missing or wrong routes")
	image, q := readSequence(path, plan, false)
	check(len(q[prime].steps) > 1 && (smoke || q[prime].board), "missing continuation or board")
	for _, r := range q[prime+1:] {
		check(samePredictions(q[prime], r) && r.reused == n-1, "changed prefix, outputs, logits or text for %s", r.tag)
	}
	out := make([]round, len(orders))
	for i, order := range orders {
		out[i].order = order
		for j, code := range order {
			out[i].runs[code-'A'] = q[prime+4+3*i+j]
		}
	}
	return image, out, q[:prime+1]
}

func reportTriples(path string, smoke bool) {
	image, rounds, setup := readTriples(path, smoke)
	ref := rounds[0].runs[0]
	fmt.Printf("image=%s Pi=%t A=generic B=scalar C=VFP matched input, prefix, text, selected and runner-up IDs and score bits.\n", image, ref.board)
	if !smoke {
		prefillSummary("C", setup)
	}
	n := len(ref.steps) - 1
	fmt.Println("round order following A_s B_s C_s A_over_C B_over_C A_att_s B_att_s C_att_s max_skew_pct")
	var aGain, bGain, temps []float64
	var latency [3][]float64
	var total, attention, first [3]float64
	for i, r := range rounds {
		var sec, att [3]float64
		var skew float64
		for j, q := range r.runs {
			sec[j], att[j] = duration(q)
			total[j] += sec[j]
			attention[j] += att[j]
			first[j] += float64(q.steps[0].elapsed) / 1e6
			skew = max(skew, q.skew)
			if q.board {
				temps = append(temps, float64(q.temp)/1e3)
			}
			latency[j] = append(latency[j], sec[j]*1e3/float64(n))
		}
		a, b := sec[0]/sec[2], sec[1]/sec[2]
		aGain = append(aGain, a)
		bGain = append(bGain, b)
		fmt.Printf("%d %s %d %.6f %.6f %.6f %.6f %.6f %.6f %.6f %.6f %.5f\n", i+1, r.order, n, sec[0], sec[1], sec[2], a, b, att[0], att[1], att[2], 100*skew)
	}
	m := float64(n * len(rounds))
	fmt.Println("route following tok_s ms_per_token attention_ms rest_ms first_mean_ms min_ms median_ms max_ms mad_pct span_pct")
	for j := 0; j < 3; j++ {
		v := latency[j]
		mid, mad, span := relativeSpreadOrSingle(v)
		fmt.Printf("%c %.0f %.6f %.3f %.3f %.3f %.3f %.3f %.3f %.3f %.5f %.5f\n", 'A'+j, m, m/total[j], 1000*total[j]/m, 1000*attention[j]/m, 1000*(total[j]-attention[j])/m, 1000*first[j]/float64(len(rounds)), slices.Min(v), mid, slices.Max(v), mad, span)
	}
	if !smoke {
		fmt.Println("permutation ratios min_x median_x max_x saved_pct")
		fmt.Println("A/C", describe(aGain))
		fmt.Println("B/C", describe(bGain))
		fmt.Printf("Timed prompts: %.3f to %.3f deg C. ARM run/end 1 GHz, idle 700 MHz, V3D 300 MHz (+/-0.1%%).\n", slices.Min(temps), slices.Max(temps))
	}
}

func relativeSpreadOrSingle(v []float64) (float64, float64, float64) {
	if len(v) == 1 {
		return v[0], 0, 0
	}
	return relativeSpread(v)
}
