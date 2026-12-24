// Command report compares Pi --trace logs in request order. Each STATS
// line is checked against the actual per-token device timestamps.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
)

type token struct {
	id, second, score, runner int64
	at                        int64
}
type trial struct {
	in, prefix      string
	out             []token
	stats           map[string]int64
	wall, wallFirst int64
}

func must(ok bool, what string) {
	if !ok {
		panic(what)
	}
}
func number(s string, base int) int64 {
	v, e := strconv.ParseInt(s, base, 64)
	if e != nil {
		panic(e)
	}
	return v
}
func fields(s []string) map[string]int64 {
	m := map[string]int64{}
	for _, x := range s {
		k, v, ok := strings.Cut(x, "=")
		if !ok || k == "text" || k == "tok_s" {
			break
		}
		_, dup := m[k]
		must(!dup, "duplicate "+k)
		m[k] = number(v, 10)
	}
	return m
}
func read(path string) []trial {
	f, e := os.Open(path)
	if e != nil {
		panic(e)
	}
	defer f.Close()
	var logs []trial
	var p trial
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := s.Text()
		parts := strings.Fields(line)
		if len(parts) == 0 {
			continue
		}
		switch parts[0] {
		case "ERROR", "FAULT":
			panic(line)
		case "INPUT":
			must(p.in == "", "unclosed trial")
			p.in = line
		case "PREFIX":
			must(p.in != "" && p.prefix == "" && len(parts) == 2 && len(p.out) == 0, "unexpected prefix")
			p.prefix = line
		case "TOKEN":
			must(p.in != "" && p.stats == nil && len(parts) == 7 && number(parts[1], 10) == int64(len(p.out)+1), "unexpected token")
			t := token{number(parts[2], 10), number(parts[4], 10), number(parts[3], 16), number(parts[5], 16), number(parts[6], 10)}
			must(t.at > 0 && (len(p.out) == 0 || t.at > p.out[len(p.out)-1].at), "invalid timestamp")
			p.out = append(p.out, t)
		case "STATS":
			must(p.stats == nil, "duplicate stats")
			p.stats = fields(parts[1:])
			for _, k := range []string{"tokens", "first_us", "decode_us", "total_us", "eos", "flags", "boost_error", "temp_mc", "run_arm", "end_arm", "idle_arm"} {
				_, ok := p.stats[k]
				must(ok, "missing "+k)
			}
			n := len(p.out)
			must(p.in != "" && n > 1 && int64(n) == p.stats["tokens"], "unexpected count")
			must(p.stats["first_us"] == p.out[0].at && p.stats["total_us"] == p.out[n-1].at && p.stats["decode_us"] == p.out[n-1].at-p.out[0].at, "bad clock")
			eos := p.out[n-1].id == 151643 || p.out[n-1].id == 151645
			must((eos && p.stats["eos"] == 1) || (!eos && p.stats["eos"] == 0), "EOS mismatch")
			must(p.stats["flags"] == 0 && p.stats["boost_error"] == 0, "board flags")
		case "RESULT":
			m := fields(parts[1:])
			p.wall = m["wall_us"]
			p.wallFirst = m["wall_first_us"]
			must(p.stats != nil && m["tokens"] == int64(len(p.out)) && m["total_us"] == p.stats["total_us"] && m["first_us"] == p.stats["first_us"] && m["decode_us"] == p.stats["decode_us"] && p.wallFirst > 0 && p.wall > p.wallFirst, "incomplete response")
			logs = append(logs, p)
			p = trial{}
		}
	}
	if e := s.Err(); e != nil {
		panic(e)
	}
	must(len(logs) > 0 && p.in == "", "missing data: "+path)
	return logs
}
func rate(n, us int64) float64 { return 1e6 * float64(n) / float64(us) }
func main() {
	strict := flag.Bool("strict", false, "require exact IDs, runners, and both scores")
	confirm := flag.Bool("confirm", false, "check the preregistered three-prompt rotation and the 5 tok/s threshold")
	flag.Parse()
	if flag.NArg() < 1 || (*strict && flag.NArg() < 2) || (*confirm && flag.NArg() != 2) {
		panic("go run report.go [-strict] [-confirm] baseline.log [candidate.log ...]")
	}
	var ref []trial
	for index, path := range flag.Args() {
		logs := read(path)
		if ref == nil {
			ref = logs
		}
		must(len(logs) == len(ref), "trial count")
		if *confirm {
			must(len(logs) == 9, "expected 3x3 trials")
			for i, l := range logs {
				which := (i/3 + i%3) % 3
				must(l.in == logs[which].in && len(strings.Fields(l.in))-1 == []int{49, 62, 50}[which] && l.prefix == "", "prompt rotation or reuse")
				must(len(l.out) == 48 || (len(l.out) < 48 && l.stats["eos"] == 1), "unexplained truncation")
			}
		}
		fmt.Println(path)
		var n, us, first, total, wall, hostAfter, words int64
		var ids, second, bits, all int
		var peak float64
		var names []string
		speeds := map[string][]float64{}
		var maxT int64
		for i, l := range logs {
			r := ref[i]
			must(l.in == r.in && l.prefix == r.prefix && l.stats["eos"] == r.stats["eos"] && len(l.out) == len(r.out), "input/length mismatch")
			for j, v := range l.out {
				base := r.out[j]
				if v.id == base.id {
					ids++
				}
				if v.second == base.second {
					second++
				}
				if v.score == base.score && v.runner == base.runner {
					bits++
				}
				peak = max(peak, math.Abs(float64(math.Float32frombits(uint32(v.score)))-float64(math.Float32frombits(uint32(base.score)))))
				all++
			}
			if len(l.out) >= 128 {
				fmt.Print("  segments (tok/s)")
				for start := 1; start < len(l.out); {
					end := min(len(l.out), (start/64+1)*64)
					fmt.Printf(" %d-%d=%.4f", start+1, end, rate(int64(end-start), l.out[end-1].at-l.out[start-1].at))
					start = end
				}
				fmt.Println()
			}
			s := l.stats
			dur := s["decode_us"]
			count := s["tokens"] - 1
			us += dur
			n += count
			total += s["total_us"]
			first += s["first_us"]
			wall += l.wall
			hostAfter += l.wall - l.wallFirst
			words += count + 1
			maxT = max(maxT, s["temp_mc"])
			if speeds[l.in] == nil {
				names = append(names, l.in)
			}
			speeds[l.in] = append(speeds[l.in], rate(count, dur))
		}
		for i, name := range names {
			v := speeds[name]
			slices.Sort(v)
			fmt.Printf("  %d input=%d  min/median/max %.5f %.5f %.5f\n", i+1, len(strings.Fields(name))-1, v[0], v[len(v)/2], v[len(v)-1])
		}
		fmt.Printf("  %d runs  %d/%d us  %.6f tok/s  host-decode %.6f  mean-first %.4fs  total %.4fs  host %.4fs  overall %.5f tok/s  peak-temp %.2f C\n", len(logs), n, us, rate(n, us), rate(n, hostAfter), float64(first)/1e6/float64(len(logs)), float64(total)/1e6, float64(wall)/1e6, rate(words, total), float64(maxT)/1000)
		if index > 0 {
			fmt.Printf("  selected=%d alternative-id=%d both-score-bits=%d out of %d  max-selected-diff=%g\n", ids, second, bits, all, peak)
		}
		if *strict || *confirm {
			must(ids == all && second == all && bits == all, "prediction mismatch")
		}
		if *confirm && index == 1 {
			must(rate(n, us) >= 5, "below 5 tok/s")
		}
	}
}
