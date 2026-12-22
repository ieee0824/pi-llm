// Report per-tile rANS durations and apply the predeclared selection rule.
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

type key struct{ frame, method, trial int }
type tile struct{ m, k, g, n int }

func require(ok bool, format string, args ...any) {
	if !ok {
		panic(fmt.Sprintf(format, args...))
	}
}
func fields(line string) (string, map[string]int) {
	s := strings.Fields(line)
	require(len(s) > 1, "invalid line %q", line)
	row := map[string]int{}
	for _, item := range s[1:] {
		name, val, ok := strings.Cut(item, "=")
		n, err := strconv.Atoi(val)
		_, dup := row[name]
		require(ok && !dup && name != "" && err == nil && n >= 0, "bad field %q", item)
		row[name] = n
	}
	return s[0], row
}
func report(r io.Reader, w, notes io.Writer) {
	sc := bufio.NewScanner(r)
	data := map[key]int{}
	shapes := map[int]tile{}
	pass, clock, done := false, false, false
	choice := -1
	require(sc.Scan() && sc.Text() == "pi-llm / sarashina2.2 SFM2", "header")
	for sc.Scan() {
		line := sc.Text()
		if line == "[done]" {
			done = clock
			break
		}
		name, p := fields(line)
		switch name {
		case "RANS":
			require(!pass, "unexpected data")
			for _, field := range strings.Fields("frame repeat method m k g symbols unpack_us") {
				_, ok := p[field]
				require(ok, "missing %s", field)
			}
			m, k, g := p["m"], p["k"], p["g"]
			require(m > 0 && k > 0 && g > 0 && p["symbols"] == m*(k+2*((k+g-1)/g)), "shape")
			at := key{p["frame"], p["method"], p["repeat"]}
			require(data[at] == 0 && p["unpack_us"] > 0, "duplicate or empty record %+v", at)
			data[at] = p["unpack_us"]
			sh := tile{m, k, g, p["symbols"]}
			if old, ok := shapes[at.frame]; ok {
				require(old == sh, "different tiles")
			}
			shapes[at.frame] = sh
		case "PASS":
			_, ok := p["candidate"]
			require(!pass && ok && p["cases"] == len(data) && p["candidate"] <= 3, "bad summary")
			pass, choice = true, p["candidate"]
		case "CLOCK":
			require(pass && !clock && p["run_arm"] == 1000000000 && p["end_arm"] == 1000000000 && p["boost_error"] == 0 && p["flags"]&15 == 0, "clock flags")
			clock = true
		default:
			require(false, "unexpected line %q", line)
		}
	}
	require(done && !sc.Scan() && sc.Err() == nil, "incomplete data")
	frames, methods := []int{0, 26, 27, 31, 35, 46, 143, 338}, []int{0, 1, 2, 3}
	if choice != 0 {
		frames = []int{1, 14, 38, 40, 43, 48, 107, 155, 211, 215, 311, 320}
		methods = []int{0, choice}
	}
	require(len(data) == 5*len(frames)*len(methods), "trial count")
	fmt.Fprintln(w, "frame,method,rows,columns,group,symbols,min_us,median_us,max_us,ns_per_symbol,vs_base")
	base, sums := map[int]int{}, map[int]int{}
	faster := 0
	for _, method := range methods {
		wins := 0
		for _, frame := range frames {
			var v [5]int
			for i := range v {
				at := key{frame, method, i + 1}
				v[i] = data[at]
				require(v[i] > 0, "missing %+v", at)
			}
			slices.Sort(v[:])
			t := shapes[frame]
			sums[method] += v[2]
			if method == 0 {
				base[frame] = v[2]
			} else if v[2] < base[frame] {
				wins++
			}
			fmt.Fprintf(w, "%d,%d,%d,%d,%d,%d,%d,%d,%d,%.4f,%.6f\n", frame, method, t.m, t.k, t.g, t.n, v[0], v[2], v[4], 1000*float64(v[2])/float64(t.n), float64(v[2])/float64(base[frame]))
		}
		fmt.Fprintf(notes, "method=%d sum_medians_us=%d delta=%.4f%% faster=%d/%d\n", method, sums[method], 100*(float64(sums[method])/float64(sums[0])-1), wins, len(frames))
		faster = wins
	}
	if choice == 0 {
		best := sums[0]
		for _, v := range sums {
			best = min(best, v)
		}
		for _, method := range methods {
			if sums[method]*100 <= best*101 {
				fmt.Fprintf(notes, "selected=%d\n", method)
				break
			}
		}
	} else {
		fmt.Fprintf(notes, "pass=%t\n", faster >= 10 && sums[choice]*100 <= sums[0]*95)
	}
}
func main() {
	require(len(os.Args) == 2, "provide one log")
	f, e := os.Open(os.Args[1])
	if e != nil {
		panic(e)
	}
	defer f.Close()
	report(f, os.Stdout, os.Stderr)
}
