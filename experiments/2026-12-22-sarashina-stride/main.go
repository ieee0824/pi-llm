// Summarize and validate the USB stride probe. Run from the repository
// root with "go run ./experiments/2026-12-22-sarashina-stride FILE.log".
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
)

type shape struct{ frame, rows, batch, group int }

var (
	explore = []shape{{35, 384, 3, 384}, {47, 384, 3, 768}, {155, 384, 1, 320}, {311, 384, 1, 32}}
	holdout = []shape{{71, 1024, 1, 4096}, {71, 1024, 7, 4096}, {131, 1024, 1, 512}, {131, 1024, 7, 512}, {215, 1024, 1, 256}, {215, 1024, 7, 256}}
	sweep   = []int{0, 4, 16, 32, 64, 96, 128, 256, 512}
)

type record map[string]int
type key struct {
	shape
	pad, round int
}

func require(ok bool, msg string, args ...any) {
	if !ok {
		panic(fmt.Sprintf(msg, args...))
	}
}
func parse(line string) (string, record) {
	fields := strings.Fields(line)
	require(len(fields) > 1, "invalid record %q", line)
	p := record{}
	for _, part := range fields[1:] {
		name, value, present := strings.Cut(part, "=")
		v, err := strconv.Atoi(value)
		_, duplicate := p[name]
		require(present && name != "" && !duplicate && err == nil && v >= 0, "bad field %q", part)
		p[name] = v
	}
	return fields[0], p
}
func summarize(r io.Reader, w, summary io.Writer) {
	sc := bufio.NewScanner(r)
	data := map[key]record{}
	var pass record
	total := 0
	done := false
	require(sc.Scan() && strings.HasPrefix(sc.Text(), "pi-llm / sarashina2.2 "), "bad header")
	for sc.Scan() {
		line := sc.Text()
		if line == "[done]" {
			require(pass != nil && !sc.Scan(), "incomplete or duplicate report")
			done = true
			break
		}
		kind, row := parse(line)
		require(pass == nil, "record after summary")
		if kind == "PASS" {
			pass = row
			continue
		}
		require(kind == "STRIDE", "unexpected line %q", line)
		for _, field := range strings.Fields("frame m n k g repeat pad pack_us lo_us gpu_us counted cycles stall quads miss l2hit l2miss") {
			_, ok := row[field]
			require(ok, "missing %s", field)
		}
		k := key{shape{row["frame"], row["m"], row["n"], row["g"]}, row["pad"], row["repeat"]}
		require(data[k] == nil && row["k"] == 4096 && row["lo_us"] <= row["gpu_us"] && row["gpu_us"] > 0 && row["counted"] <= 1, "invalid or duplicate %+v", k)
		data[k] = row
		total += row["m"] * row["n"]
	}
	require(sc.Err() == nil && done && pass != nil && pass["cases"] == len(data) && total == pass["values"] && pass["v3d"] > 0, "test not complete")
	cases, pads := explore, sweep
	if pass["pad"] != 0 {
		require(slices.Contains(sweep, pass["pad"]), "unplanned padding")
		cases, pads = holdout, []int{0, pass["pad"]}
	}
	require(len(data) == 5*len(cases)*len(pads), "trial count %d", len(data))
	fmt.Fprintln(w, "frame,rows,batch,group,padding,us_min,us_median,us_max,us_lower_median,pack_us,cycles,stall,quads,miss,l2hit,l2miss,counted,vs_base")
	sums := map[int]int{}
	base := map[shape]int{}
	faster := 0
	for _, pad := range pads {
		for _, c := range cases {
			var rows [5]record
			for it := 1; it <= 5; it++ {
				k := key{c, pad, it}
				rows[it-1] = data[k]
				require(data[k] != nil, "missing trial %+v", k)
			}
			stat := func(field string, i int) int {
				var a [5]int
				for j, row := range rows {
					a[j] = row[field]
				}
				slices.Sort(a[:])
				return a[i]
			}
			med := stat("gpu_us", 2)
			if pad == 0 {
				base[c] = med
			} else if med < base[c] {
				faster++
			}
			sums[pad] += med
			fmt.Fprintf(w, "%d,%d,%d,%d,%d,%d,%d,%d", c.frame, c.rows, c.batch, c.group, pad, stat("gpu_us", 0), med, stat("gpu_us", 4))
			for _, field := range strings.Fields("lo_us pack_us cycles stall quads miss l2hit l2miss") {
				fmt.Fprintf(w, ",%d", stat(field, 2))
			}
			fmt.Fprintf(w, ",%d,%.6f\n", stat("counted", 0), float64(med)/float64(base[c]))
		}
		fmt.Fprintf(summary, "pad=%d sum_medians_us=%d vs_base=%.6f\n", pad, sums[pad], float64(sums[pad])/float64(sums[0]))
	}
	if pass["pad"] == 0 {
		minSum := sums[0]
		for _, v := range sums {
			minSum = min(v, minSum)
		}
		for _, p := range pads {
			if sums[p]*100 <= minSum*101 {
				fmt.Fprintf(summary, "selected=%d\n", p)
				break
			}
		}
	} else {
		fmt.Fprintf(summary, "faster=%d/%d improvement=%.4f%% pass=%t\n", faster, len(cases), 100*(1-float64(sums[pass["pad"]])/float64(sums[0])), faster == len(cases) && sums[pass["pad"]]*5 <= sums[0]*4)
	}
}

func main() {
	require(len(os.Args) == 2, "provide one stride log")
	f, err := os.Open(os.Args[1])
	if err != nil {
		panic(err)
	}
	defer f.Close()
	summarize(f, os.Stdout, os.Stderr)
}
