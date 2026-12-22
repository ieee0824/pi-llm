package main

import (
	"math"
	"os"
	"slices"
	"strconv"
	"testing"
)

// Enumerate each rooted tree as one assignment of a parent to every
// vertex other than zero, rejecting self-loops and cycles.
func TestTreeExamples(t *testing.T) {
	for _, example := range []struct {
		axes               []int
		want, cases, lower int
	}{
		{[]int{0, 1}, 12, 128, 12}, {[]int{0, 0, 1}, 17, 64, 16},
	} {
		a := [][2]int{{0, 0}, {1, 1}, {1, 3}, {3, 1}, {3, 3}}
		var counts [][]int
		least := math.MaxInt
		for id := range 625 {
			var p [5]int
			z := id
			for i := 1; i <= 4; i++ {
				p[i] = z % 5
				z /= 5
			}
			ok := true
			sums := make([]int, len(example.axes))
			cost := 0
			for j := 1; j <= 4; j++ {
				v := j
				for steps := 0; steps < 4 && v != 0; steps++ {
					v = p[v]
				}
				if v != 0 {
					ok = false
					break
				}
				for k, u := range example.axes {
					if a[j][u] != a[p[j]][u] {
						sums[k]++
						cost += 2
					}
				}
			}
			if ok {
				counts = append(counts, sums)
				least = min(least, cost)
			}
		}
		best, n := math.MaxInt, 0
		for _, l := range counts {
			for _, r := range counts {
				sum := 0
				for i, x := range l {
					sum += x * r[i]
				}
				if sum < best {
					best, n = sum, 0
				}
				if sum == best {
					n++
				}
			}
		}
		lower := 2*least - 4*len(example.axes)
		if len(counts) != 125 || best != example.want || n != example.cases || lower != example.lower {
			t.Fatalf("axes %v: trees=%d, minimum=%d, optimal pairs=%d, bound=%d", example.axes, len(counts), best, n, lower)
		}
		t.Logf("width %d, 125 trees, 15625 pairs: lower=%d, minimum=%d, pairs=%d", len(example.axes), lower, best, n)
	}
}

func median(x []float64) float64 {
	a := slices.Clone(x)
	slices.Sort(a)
	return (a[(len(a)-1)/2] + a[len(a)/2]) / 2
}

func TestDeviceExamples(t *testing.T) {
	src := os.Getenv("FM_REVIEW_RESULTS")
	if src == "" {
		t.Skip("run verify.sh against the pinned FMatrix archive")
	}
	type key struct{ kind, n, method string }
	series := map[key][]float64{}
	add := func(k key, r row, us float64) {
		if r["round"] == "-1" {
			return
		}
		a := series[k]
		if num(r["round"]) != len(a) || us <= 0 {
			t.Fatal(k, "invalid trial order")
		}
		series[k] = append(a, us)
	}
	for _, f := range []string{"size25", "xl25"} {
		for _, r := range records(src + "/pi-v25-" + f + ".csv") {
			if r["version"] != "25" || r["vocab"] != "8" || r["span"] != "64" {
				t.Fatal("unexpected v25 fixture")
			}
			add(key{"synthetic", r["n"], r["method"]}, r, decimal(r["encode_us"])+decimal(r["multiply_us"]))
		}
	}
	used := 0
	for _, r := range records(src + "/v25-profile.csv") {
		k := key{"synthetic", r["n"], r["method"]}
		got := series[k]
		base := series[key{"synthetic", k.n, r["base"]}]
		if len(got) != 6 || len(base) != 6 {
			t.Fatal(k, len(got), len(base))
		}
		var ratios []float64
		for i, g := range got {
			ratios = append(ratios, base[i]/g)
		}
		if !closeTo(median(got), r["first_us"]) || strconv.FormatFloat(median(ratios), 'f', 4, 64) != r["paired_ratio"] {
			t.Fatal(k, median(got), r["first_us"], median(ratios), r["paired_ratio"])
		}
		if k.method == "row16" {
			if num(k.n) >= 40 && slices.Min(ratios) <= 1 {
				t.Fatal("no crossover", k)
			}
			if k.n == "4096" || k.n == "24" {
				t.Logf("v25 %s: %.1f -> %.1f us, paired %.6fx", k.n, median(base), median(got), median(ratios))
			}
		}
		used++
	}
	if used != 140 || len(series) != used {
		t.Fatalf("v25 got %d series, %d checked", len(series), used)
	}
	payload := map[key]int{}
	for _, f := range []string{"cross", "random", "diagonal"} {
		n := "512"
		if f == "cross" {
			n = "1024"
		}
		for _, r := range records(src + "/pi-v27-" + f + ".csv") {
			if r["m"] != n || r["n"] != n {
				continue
			}
			if r["version"] != "27" {
				t.Fatal("unexpected v27 fixture")
			}
			k := key{f, r["n"], r["method"]}
			add(k, r, decimal(r["device_us"])/decimal(r["reps"]))
			b := num(r["request_bytes"]) - 24
			if prev, ok := payload[k]; ok && prev != b {
				t.Fatal("payload mismatch", k)
			}
			payload[k] = b
		}
	}
	used = 0
	for _, r := range records(src + "/v27-candidates.csv") {
		k := key{r["case"], r["n"], r["method"]}
		if _, ok := payload[k]; !ok {
			continue
		}
		a := series[k]
		if len(a) != 6 || !closeTo(median(a), r["median_us"]) || strconv.Itoa(payload[k]) != r["payload_bytes"] {
			t.Fatal(k, len(a), median(a), r["median_us"], payload[k], r["payload_bytes"])
		}
		used++
	}
	if len(payload) != used || used < 9 {
		t.Fatalf("v27 got %d series, %d checked", len(payload), used)
	}
	t.Logf("v25 140 conditions, v27 %d conditions, 6 timed trials each", used)
}
