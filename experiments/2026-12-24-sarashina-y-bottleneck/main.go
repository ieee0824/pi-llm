// Independent replay of the UART/USB traces. All times in the input are us.
// Run from the repository root. See the adjacent experiment note.
package main

import (
	"bufio"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
)

type record map[string]float64

func require(ok bool, format string, args ...any) {
	if !ok {
		panic(fmt.Sprintf(format, args...))
	}
}
func num(s string) int {
	v, e := strconv.Atoi(s)
	require(e == nil, "invalid number %q", s)
	return v
}
func parse(words []string) record {
	m := record{}
	for _, f := range words {
		k, v, ok := strings.Cut(f, "=")
		_, dup := m[k]
		require(ok && !dup && k != "", "bad measurement %q", f)
		m[k] = float64(num(v))
	}
	return m
}
func scan(path string, fn func([]string)) {
	f, err := os.Open(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	s.Buffer(nil, 1<<20)
	for s.Scan() {
		if w := strings.Fields(s.Text()); len(w) > 0 {
			fn(w)
		}
	}
	if err := s.Err(); err != nil {
		panic(err)
	}
}
func (p record) sum(keys string) (s float64) {
	for _, k := range strings.Fields(keys) {
		v, ok := p[k]
		require(ok, "missing %s", k)
		s += v
	}
	return
}
func avg(rs []record) record {
	require(len(rs) > 0, "no samples")
	a := record{}
	for _, p := range rs {
		for k, v := range p {
			a[k] += v / float64(len(rs))
		}
	}
	return a
}
func values(rs []record, k string) []float64 {
	var r []float64
	for _, p := range rs {
		r = append(r, p.sum(k))
	}
	slices.Sort(r)
	return r
}
func median(rs []record, k string) float64 {
	a := values(rs, k)
	return (a[(len(a)-1)/2] + a[len(a)/2]) / 2
}

const phases = "kv_put kv_zero kv_poll kv_qk kv_soft kv_pv"
const projection = "proj_q proj_k proj_v proj_o proj_gate proj_up proj_down proj_head"
const exclusive = "unpack cpu prep wait collect attention gate"

type query struct {
	input  []string
	reused int
	mode   string
	tokens []string // selected ID, score bits, runner-up ID and score bits
	rows   []record
	wall   int
	endARM int
}

// TOKEN time is cumulative and is captured before reporting that token.
// Compute each prediction's elapsed time, not its share of cumulative time.
func readQueries(path string) []query {
	var result []query
	var q query
	var p record
	var prev int
	var active, checked bool
	scan(path, func(w []string) {
		switch w[0] {
		case "INPUT":
			require(!active && len(w) > 4, "bad INPUT")
			active, checked, prev = true, false, 0
			q = query{input: w[1:]}
		case "PREFIX":
			require(active, "unexpected prefix")
			q.reused = num(w[1])
			require(q.reused >= 0 && q.reused < len(q.input), "bad prefix")
		case "PROFILE":
			require(active && p == nil && len(w) > 3 && num(w[2]) == len(q.rows)+1, "unmatched PROFILE")
			if q.mode == "" {
				q.mode = w[1]
			}
			require(q.mode == w[1], "mixed modes")
			p = parse(w[3:])
		case "TOKEN":
			require(p != nil && len(w) == 7 && num(w[1]) == len(q.rows)+1, "unmatched TOKEN")
			t := num(w[6])
			p["elapsed"] = float64(t - prev)
			prev = t
			p["rest"] = p["elapsed"] - p.sum(exclusive)
			p["outside"] = p["elapsed"] - p["attention"]
			p["end"] = float64(len(q.input) + len(q.rows))
			batch := 1
			if len(q.rows) == 0 {
				batch = (len(q.input) - q.reused + 15) / 16
			}
			require(p["frames"] == float64(batch*240+25) && p["elapsed"] > 0 && p["embed"] <= p["unpack"] && p["rest"] >= 0, "invalid accounting %v", p)
			if q.mode == "Y" {
				require(p["cpu"] == 0 && math.Abs(p["v3d"]-300e6) <= 1000 && p["calls"] == p["frames"] && p["gpu_lo"] <= p["gpu_hi"] && p["overlap_lo"] <= p["overlap_hi"] && p["overlap_hi"] <= p["gpu_hi"], "invalid GPU accounting")
			}
			if _, ok := p["kv_qk"]; ok {
				p["kv_rest"] = p["attention"] - p.sum(phases)
				p["linear"] = p.sum(projection)
				require(p["kv_rest"] >= 0 && p["linear"]+p["attention"] <= p["elapsed"], "nested measurement outside parent")
			}
			q.tokens = append(q.tokens, strings.Join(w[2:6], " "))
			q.rows = append(q.rows, p)
			p = nil
		case "STATS":
			s := parse(w[1:])
			require(active && p == nil && len(q.rows) > 0 && len(q.rows) == int(s["tokens"]) && s["total_us"] == float64(prev) && s["first_us"] == q.rows[0]["elapsed"] && s["decode_us"] == s["total_us"]-s["first_us"], "inconsistent STATS")
			if q.mode == "Y" {
				q.endARM = int(s["end_arm"])
				require(s["boost_error"] == 0 && s["flags"] == 0 && s["run_arm"] == 1e9 && math.Abs(s["end_arm"]-1e9) <= 2000 && s["idle_arm"] == 700e6, "board clocks")
			}
			checked = true
		case "RESULT":
			require(active && checked, "RESULT missing STATS")
			for _, v := range w {
				if n, ok := strings.CutPrefix(v, "wall_us="); ok {
					q.wall = num(n)
				}
			}
			require(q.wall > 0, "missing wall time")
			result = append(result, q)
			active = false
		case "ERROR":
			require(!active && len(w) == 2 && w[1] == "context", "unexpected error: %v", w)
		case "FAIL":
			panic("failed run")
		}
	})
	require(!active && p == nil && len(result) > 0, "incomplete log %s", path)
	return result
}

// QEMU's virtual system timer and the host monotonic clock can advance
// differently across host sleep. Discard timing for the whole request
// (including all generated tokens), but still verify every score and ID.
func (q query) skew() float64 {
	total := 0.
	for _, r := range q.rows {
		total += r["elapsed"]
	}
	return math.Abs(total-float64(q.wall)) / float64(q.wall)
}

func main() {
	args := os.Args[1:]
	switch {
	case len(args) == 2 && args[0] == "board":
		board(readQueries(args[1]))
	case len(args) == 2 && args[0] == "layer":
		layer(args[1])
	case len(args) == 3 && args[0] == "compare":
		compare(readQueries(args[1]), readQueries(args[2]))
	case len(args) == 3 && args[0] == "qpu":
		qpu(args[1], args[2])
	case len(args) == 3 && args[0] == "legacy":
		legacy(args[1], args[2])
	case len(args) == 3 && args[0] == "format":
		reportFormats(formats(args[1], false), formats(args[2], true))
	default:
		fmt.Fprintln(os.Stderr, "use board pi.log | layer qemu.log | compare qemu.log control.log | qpu pi.log build-dir | legacy old-log-dir pi.log | format normal.log icount.log")
		os.Exit(2)
	}
}
