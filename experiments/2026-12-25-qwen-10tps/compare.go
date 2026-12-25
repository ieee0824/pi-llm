//go:build ignore

// Compare traces without assuming that all variants stop at the same EOS.
// Sort by request index only. Never count scores after a divergent prefix as
// teacher-forced predictions of the same position.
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

func require(ok bool, msg string) {
	if !ok {
		panic(msg)
	}
}
func parse(s string, base int) int64 {
	v, e := strconv.ParseInt(s, base, 64)
	if e != nil {
		panic(e)
	}
	return v
}

type point struct{ id, score, next, second, at int64 }
type span struct {
	input, prefix string
	tokens        []point
	data          map[string]int64
	wall, wait    int64
}

func fields(parts []string) map[string]int64 {
	x := map[string]int64{}
	for _, s := range parts {
		k, v, ok := strings.Cut(s, "=")
		if !ok || k == "tok_s" || k == "text" {
			break
		}
		_, dup := x[k]
		require(!dup, "duplicate field "+k)
		x[k] = parse(v, 10)
	}
	return x
}
func scan(path string) []span {
	f, e := os.Open(path)
	if e != nil {
		panic(e)
	}
	defer f.Close()
	var result []span
	var r span
	s := bufio.NewScanner(f)
	s.Buffer(nil, 1024*1024)
	for s.Scan() {
		line := s.Text()
		p := strings.Fields(line)
		if len(p) == 0 {
			continue
		}
		switch p[0] {
		case "FAULT", "ERROR":
			panic(line)
		case "INPUT":
			require(r.input == "" && len(p) > 1, "invalid input")
			r.input = line
		case "PREFIX":
			require(r.input != "" && r.prefix == "" && len(r.tokens) == 0, "invalid prefix")
			r.prefix = line
		case "TOKEN":
			n := len(r.tokens)
			require(r.input != "" && r.data == nil && len(p) == 7 && parse(p[1], 10) == int64(n+1), "token sequence")
			v := point{parse(p[2], 10), parse(p[3], 16), parse(p[4], 10), parse(p[5], 16), parse(p[6], 10)}
			require(v.at > 0 && (n == 0 || v.at > r.tokens[n-1].at), "time order")
			r.tokens = append(r.tokens, v)
		case "STATS":
			require(r.data == nil && len(r.tokens) > 1, "missing token data")
			x := fields(p[1:])
			r.data = x
			for _, k := range []string{"tokens", "eos", "temp_mc", "first_us", "decode_us", "total_us", "flags", "boost_error", "run_arm", "idle_arm", "end_arm"} {
				_, ok := x[k]
				require(ok, "missing "+k)
			}
			require(x["tokens"] == int64(len(r.tokens)) && x["first_us"] == r.tokens[0].at && x["total_us"] == r.tokens[len(r.tokens)-1].at && x["decode_us"] == x["total_us"]-x["first_us"], "time mismatch")
			require(x["flags"] == 0 && x["boost_error"] == 0, "board flags")
		case "RESULT":
			t := fields(p[1:])
			require(r.data != nil, "missing stats")
			for _, k := range []string{"tokens", "first_us", "decode_us", "total_us"} {
				require(t[k] == r.data[k], "result "+k)
			}
			r.wall, r.wait = t["wall_us"], t["wall_first_us"]
			require(r.wall > r.wait && r.wait > 0, "receiver time")
			result = append(result, r)
			r = span{}
		}
	}
	if s.Err() != nil {
		panic(s.Err())
	}
	require(len(result) > 0 && r.input == "", "incomplete log")
	return result
}

func rate(n, us int64) float64 { return float64(n) * 1e6 / float64(us) }
func main() {
	confirm := flag.Bool("confirm", false, "require the 4 x 3 rotation, no reuse, 48 tokens or EOS")
	target := flag.Float64("target", 10, "minimum decode tokens per second for confirm_ok")
	ids := flag.Bool("ids", false, "require the same sequence, length and EOS as the reference")
	strict := flag.Bool("strict", false, "fail unless both IDs and scores match every position")
	flag.Parse()
	require(*target > 0 && !math.IsInf(*target, 0), "invalid decode target")
	require(flag.NArg() > 0, "need reference log then zero or more test logs")
	var ref []span
	for _, path := range flag.Args() {
		logs := scan(path)
		if ref == nil {
			ref = logs
		}
		require(len(ref) == len(logs), "number of trials")
		if *confirm {
			require(len(logs) == 12, "expected 12 trials")
		}
		var first, total, n, ts, wall, rx, temp, offered, served, tried, verified int64
		var same, eq, bits, common, identical int
		var peak float64
		var order []string
		var waveN, waveTime [3]int64
		var fullScan, extraSearch, eos, build, v3dMin, v3dMax int64
		v3dMin = 1 << 60
		runs := map[string][]float64{}
		var aMin, aMax, idleMin, idleMax int64 = 1 << 60, 0, 1 << 60, 0
		fmt.Println(path)
		for i, t := range logs {
			a := ref[i]
			x := t.data
			require(a.input == t.input && a.prefix == t.prefix, "different request")
			if *confirm {
				k := (i/4 + i%4) % 4
				require(t.input == logs[k].input && t.prefix == "", "order or reuse")
				require(len(t.tokens) <= 48 && (len(t.tokens) == 48 || x["eos"] == 1), "unexpected stop")
				for j := 0; j < min(i, 4); j++ {
					if i < 4 {
						require(t.input != logs[j].input, "duplicate request")
					}
				}
				if i >= 4 {
					require(len(logs[k].tokens) == len(t.tokens), "inconsistent lengths on repeat")
					for j, v := range t.tokens {
						z := logs[k].tokens[j]
						require(v.id == z.id && v.score == z.score && v.next == z.next && v.second == z.second, "not repeatable")
					}
				}
			}
			ok := len(t.tokens) == len(a.tokens) && a.data["eos"] == x["eos"]
			for j := 0; j < min(len(t.tokens), len(a.tokens)); j++ {
				v, z := t.tokens[j], a.tokens[j]
				common++
				if v.next == z.next {
					eq++
				}
				if v.score == z.score && v.second == z.second {
					bits++
				}
				if v.id != z.id {
					fmt.Printf(" run=%d divergence=%d expected=%d actual=%d\n", i+1, j+1, z.id, v.id)
					ok = false
					break
				}
				same++
				peak = max(peak, math.Abs(float64(math.Float32frombits(uint32(v.score)))-float64(math.Float32frombits(uint32(z.score)))))
			}
			if ok {
				identical++
			}
			if *confirm {
				waveN[i/4] += x["tokens"] - 1
				waveTime[i/4] += x["decode_us"]
			}
			fullScan += x["full_rescan"]
			extraSearch += x["search_n"]
			build = max(build, x["search_build_us"])
			eos += x["eos"]
			if h, ok := x["v3d"]; ok {
				v3dMin = min(v3dMin, h)
				v3dMax = max(v3dMax, h)
			}
			ts += x["decode_us"]
			first += x["first_us"]
			total += x["total_us"]
			n += x["tokens"] - 1
			wall += t.wall
			rx += t.wall - t.wait
			tried += x["proposed"]
			verified += x["verified"]
			offered += x["offered"]
			served += x["shortlist"]
			temp = max(temp, x["temp_mc"])
			aMin = min(aMin, x["run_arm"], x["end_arm"])
			aMax = max(aMax, x["run_arm"], x["end_arm"])
			idleMin = min(idleMin, x["idle_arm"])
			idleMax = max(idleMax, x["idle_arm"])
			if runs[t.input] == nil {
				order = append(order, t.input)
			}
			runs[t.input] = append(runs[t.input], rate(x["tokens"]-1, x["decode_us"]))
		}
		for i, k := range order {
			v := runs[k]
			slices.Sort(v)
			fmt.Printf(" input%d length=%d runs=%d min/median/max %.5f %.5f %.5f\n", i+1, len(strings.Fields(k))-1, len(v), v[0], (v[(len(v)-1)/2]+v[len(v)/2])/2, v[len(v)-1])
		}
		r := rate(n, ts)
		fmt.Printf(" n=%d decode_us=%d decode=%.6f host=%.6f mean_first=%.4fs elapsed=%.4fs overall=%.5f host_total=%.4fs peak_temp=%.3fC active_Hz=%d..%d idle_Hz=%d..%d\n", n, ts, r, rate(n, rx), float64(first)/1e6/float64(len(logs)), float64(total)/1e6, rate(n+int64(len(logs)), total), float64(wall)/1e6, float64(temp)/1000, aMin, aMax, idleMin, idleMax)
		fmt.Printf(" complete_equal=%d/%d compared_on_same_prefix=%d selected=%d second=%d both_bits=%d max_selected_diff=%.8g verified=%d/%d shortlist=%d/%d\n", identical, len(logs), common, same, eq, bits, peak, verified, tried, served, offered)
		if *confirm {
			var t [3]float64
			mean := 0.
			for k := range t {
				t[k] = rate(waveN[k], waveTime[k])
				mean += t[k] / 3
			}
			sd := 0.
			for _, a := range t {
				sd += (a - mean) * (a - mean) / 2
			}
			fmt.Printf(" rotations=%.6f,%.6f,%.6f sample_sd=%.6f stop_eos=%d", t[0], t[1], t[2], math.Sqrt(sd), eos)
			if v3dMax > 0 {
				fmt.Printf(" v3d_Hz=%d..%d", v3dMin, v3dMax)
			}
			if build > 0 {
				fmt.Printf(" search_build_us=%d search_n=%d full_rescan=%d", build, extraSearch, fullScan)
			}
			fmt.Println()
			fmt.Printf(" confirm_ok=%v\n", r >= *target && identical == len(logs))
		}
		if *ids {
			require(identical == len(logs), "output mismatch")
		}
		if *strict {
			require(identical == len(logs) && eq == common && bits == common, "bitwise mismatch")
		}
	}
}
