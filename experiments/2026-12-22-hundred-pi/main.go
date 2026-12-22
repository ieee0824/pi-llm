// Summarize the four paired ARM trials from their recorded CSV.
// Run from this directory, or pass the real and emulated CSV paths.
package main

import (
	"encoding/csv"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

func ensure(ok bool, format string, args ...any) {
	if !ok {
		fmt.Fprintf(os.Stderr, format+"\n", args...)
		os.Exit(1)
	}
}
func input(path string) [][]string {
	f, err := os.Open(path)
	ensure(err == nil, "open %s: %v", path, err)
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	ensure(err == nil && len(rows) == 17 && len(rows[0]) == 10, "bad CSV %s: %v", path, err)
	return rows[1:]
}
func value(v string) float64 {
	n, err := strconv.ParseUint(v, 10, 64)
	ensure(err == nil, "bad value %q", v)
	return float64(n)
}
func median(x []float64) float64 {
	a := slices.Clone(x)
	slices.Sort(a)
	return (a[(len(a)-1)/2] + a[len(a)/2]) / 2
}
func main() {
	path, qpath := "pi.csv", "qemu-results.csv"
	if len(os.Args) == 3 {
		path, qpath = os.Args[1], os.Args[2]
	} else {
		ensure(len(os.Args) == 1, "usage: go run . [pi.csv qemu-results.csv]")
	}
	real, ref := input(path), input(qpath)
	var names = []string{"Q4", "Q4-row", "W50", "W50-fm"}
	sequence := [4]string{"1243", "2314", "3421", "4132"}
	times, requests := map[string][]float64{}, map[string][]float64{}
	readings := map[string][]float64{}
	same := 0
	for i, r := range real {
		round, ord := i/4, i%4
		m := names[sequence[round][ord]-'1']
		ensure(r[0] == strconv.Itoa(round+1) && r[1] == strconv.Itoa(ord+1) && r[2] == m && r[6] == "16" && r[3] != "" && strings.HasPrefix(r[4], r[3]), "wrong trial %d", i+1)
		if slices.Equal(r[:7], ref[i][:7]) {
			same++
		} else {
			fmt.Printf("QEMU mismatch on trial %d\n", i+1)
		}
		us, all := value(r[7]), value(r[8])
		ensure(us > 0 && all >= us, "invalid trial %d timings", i+1)
		times[m] = append(times[m], us/1e6)
		requests[m] = append(requests[m], all/1e6)
		for _, field := range strings.Fields(r[9]) {
			k, v, ok := strings.Cut(field, "=")
			if ok && v != "na" {
				readings[k] = append(readings[k], value(v))
			}
		}
	}
	fmt.Printf("Text and fingerprint vs QEMU %d/16\n", same)
	for _, k := range []string{"run_arm", "end_arm", "arm", "temp_mc", "throttled", "timeout", "boost_error"} {
		v := readings[k]
		if len(v) == 0 {
			fmt.Printf("%s unavailable\n", k)
			continue
		}
		fmt.Printf("%s n=%d min=%.0f max=%.0f\n", k, len(v), slices.Min(v), slices.Max(v))
	}
	for _, m := range names {
		x := times[m]
		t := median(x)
		fmt.Printf("%s generation_s=%.6f median=%.6f tok/s=%.4f median_request_s=%.6f\n", m, x, t, 16/t, median(requests[m]))
	}
	for _, i := range []int{0, 2} {
		a, b := names[i], names[i+1]
		x, y := times[a], times[b]
		wins, text, fp := 0, 0, 0
		var ratios []float64
		for j := range 4 {
			var left, right []string
			for _, r := range real[j*4 : j*4+4] {
				if r[2] == a {
					left = r
				}
				if r[2] == b {
					right = r
				}
			}
			ensure(left[3] == right[3], "different prompts in round %d", j+1)
			if left[4] == right[4] {
				text++
			}
			if left[5] == right[5] {
				fp++
			}
			if x[j] > y[j] {
				wins++
			}
			ratios = append(ratios, x[j]/y[j])
		}
		fmt.Printf("%s -> %s text=%d/4 fingerprints=%d/4 faster=%d/4 speedup=%.4f ratios=%.4f median_ratio=%.4f\n", a, b, text, fp, wins, median(x)/median(y), ratios, median(ratios))
	}
}
