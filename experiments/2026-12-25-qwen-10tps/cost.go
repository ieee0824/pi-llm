//go:build ignore

// Summarize stage times AFTER checking the same traces with compare.go.
// Count only committed tokens. Time spent on rejected guesses stays in
// the measurements. GPU counters inside a stage are not additional time.
package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

func number(s string) int64 {
	n, e := strconv.ParseInt(s, 10, 64)
	if e != nil {
		panic(e)
	}
	return n
}

func summarize(path string) {
	f, err := os.Open(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	stages := []string{"misc", "qkv", "attn", "out", "ff", "down", "head", "top"}
	var requests int64
	var ticks []int64
	results := make(map[string]int64)
	r := bufio.NewScanner(f)
	r.Buffer(nil, 1<<20)
	fmt.Println(path)
	for r.Scan() {
		fields := strings.Fields(r.Text())
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "TOKEN":
			if len(fields) != 7 || int64(len(ticks))+1 != number(fields[1]) {
				panic("token sequence")
			}
			ticks = append(ticks, number(fields[6]))
		case "STATS":
			row := map[string]int64{}
			for _, v := range fields[1:] {
				k, s, ok := strings.Cut(v, "=")
				if !ok {
					panic(v)
				}
				row[k] = number(s)
				results[k] += row[k]
			}
			n := len(ticks)
			if n < 2 || row["tokens"] != int64(n) || row["decode_us"] != ticks[n-1]-ticks[0] || row["flags"] != 0 || row["boost_error"] != 0 {
				panic("invalid trial")
			}
			for _, stage := range stages {
				if _, ok := row["d_"+stage]; !ok {
					panic("need qwen-clock firmware")
				}
			}
			requests++
			if n >= 128 {
				// For a verified pair the time charged to a single position
				// is uneven. Use fixed 64-token spans and disclose boundaries.
				for end := 64; end <= n; end += 64 {
					start := max(end-64, 1)
					fmt.Printf(" positions=%d..%d decode=%.5f\n", start+1, end, 1e6*float64(end-start)/float64(ticks[end-1]-ticks[start-1]))
				}
			}
			ticks = ticks[:0]
		}
	}
	if r.Err() != nil || len(ticks) != 0 || requests == 0 {
		panic("incomplete trace")
	}
	fmt.Printf(" requests=%d proposed=%d verified=%d full_rescan=%d\n", requests, results["proposed"], results["verified"], results["full_rescan"])
	for _, phase := range []string{"p", "d"} {
		count, us := requests, results["first_us"]
		if phase == "d" {
			count, us = results["tokens"]-requests, results["decode_us"]
		}
		ms := func(v int64) float64 { return float64(v) / 1e3 / float64(count) }
		fmt.Printf(" %s count=%d ms=%.5f", phase, count, ms(us))
		left := us
		for _, s := range stages {
			cost := results[phase+"_"+s]
			fmt.Printf(" %s=%.5f", s, ms(cost))
			left -= cost
		}
		if left < 0 {
			panic("overlapping stage times")
		}
		fmt.Printf(" outside=%.5f\n", ms(left))
	}
}

func main() {
	if len(os.Args) < 2 {
		panic("usage: go run cost.go <qwen-clock.log> ...")
	}
	for _, f := range os.Args[1:] {
		summarize(f)
	}
}
