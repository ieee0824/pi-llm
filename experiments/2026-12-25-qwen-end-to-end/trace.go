// Trace reader for the archived QW41 runs in this experiment. Keep simulated
// traces out of the board timing path, even when given a misleading filename.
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

type stats map[string]int64
type point struct{ id, logit, next, second, at int64 }
type trace struct {
	input  []int64
	prefix int
	chunks []int
	tokens []point
	stats
	simulation bool
	image      string
	answer     string
}

func check(ok bool, format string, args ...any) {
	if !ok {
		panic(fmt.Sprintf(format, args...))
	}
}

func number(s string, base int) int64 {
	n, e := strconv.ParseInt(s, base, 64)
	check(e == nil, "invalid integer %q", s)
	return n
}

func fields(parts []string) stats {
	m := stats{}
	for _, p := range parts {
		key, s, ok := strings.Cut(p, "=")
		if key == "tok_s" {
			continue
		}
		_, had := m[key]
		check(ok && !had && key != "", "malformed or duplicate attribute %q", p)
		m[key] = number(s, 10)
	}
	return m
}

func (m stats) need(k string) int64 {
	n, ok := m[k]
	check(ok && n >= 0, "missing or negative %s", k)
	return n
}

func (t trace) validate(r stats) {
	m := t.stats
	check(len(t.tokens) > 0 && m != nil, "missing TOKEN or STATS")
	for _, k := range []string{"first_us", "decode_us", "total_us", "tokens"} {
		check(m.need(k) == r.need(k), "RESULT disagrees on %s", k)
	}
	check(m["tokens"] == int64(len(t.tokens)) && m.need("first_us") == t.tokens[0].at &&
		m["total_us"] == t.tokens[len(t.tokens)-1].at && m["total_us"] == m["first_us"]+m["decode_us"], "count or timing mismatch")
	check(m.need("eos") <= 1 && r.need("wall_first_us") > 0 && r.need("wall_us") >= r["wall_first_us"], "bad end markers")
	for i, tok := range t.tokens {
		check((tok.id == 151645 || tok.id == 151643) == (m["eos"] == 1 && i == len(t.tokens)-1), "unexpected EOS marker")
	}
	for _, k := range []string{"wall_us", "wall_first_us"} {
		m[k] = r[k]
	}
	check(t.prefix < len(t.input), "prefix consumed final token")
	if t.simulation {
		return
	}
	check(m.need("flags") == 0 && m.need("boost_error") == 0, "board fault")
	for k, want := range map[string]int64{"run_arm": 1e9, "end_arm": 1e9, "idle_arm": 7e8, "v3d": 3e8} {
		v := m.need(k)
		check(v >= want-5000 && v <= want+5000, "unexpected %s=%d", k, v)
	}
	check(m.need("temp_mc") > 0, "temperature missing")
	check(m.need("verified") <= m.need("proposed") && m["proposed"]+m["verified"] <= m["tokens"]-1, "invalid proposal counts")
}

func parse(rd io.Reader, name string, sim bool) (out []trace) {
	line := 0
	defer func() {
		if e := recover(); e != nil {
			panic(fmt.Sprintf("%s line %d: %v", name, line, e))
		}
	}()
	s := bufio.NewScanner(rd)
	s.Buffer(nil, 1024*1024)
	active := trace{}
	qemu := false
	var image string
	for s.Scan() {
		line++
		raw, answer, _ := strings.Cut(s.Text(), " text=")
		p := strings.Fields(raw)
		if len(p) == 0 {
			continue
		}
		switch p[0] {
		case "QEMU":
			if len(p) >= 2 && p[1] == "ready" {
				check(strings.Contains(raw, "model=be34a60c layout=qw41"), "unexpected simulated weights")
				check(len(p) >= 3 && !qemu && strings.HasPrefix(p[2], "image="), "unexpected boot")
				image = p[2]
				qemu = true
			}
		case "FAULT", "ERROR", "PANIC":
			panic(raw)
		case "INPUT":
			check(active.input == nil && len(p) > 1, "nested or empty request")
			active = trace{prefix: -1, simulation: sim, image: image}
			for _, v := range p[1:] {
				active.input = append(active.input, number(v, 10))
			}
		case "PREFIX":
			check(len(p) == 2 && active.input != nil && active.prefix < 0 && len(active.tokens) == 0, "invalid prefix")
			active.prefix = int(number(p[1], 10))
			check(active.prefix >= 0, "negative prefix")
		case "LAYER":
			check(len(p) == 3 && active.input != nil, "invalid layer")
			if len(active.tokens) == 0 && p[2] == "24" {
				active.chunks = append(active.chunks, int(number(p[1], 10)))
			}
		case "TOKEN":
			n := len(active.tokens)
			check(active.input != nil && active.stats == nil && len(p) == 7 && number(p[1], 10) == int64(n+1), "invalid token sequence")
			tok := point{number(p[2], 10), number(p[3], 16), number(p[4], 10), number(p[5], 16), number(p[6], 10)}
			check(tok.at > 0 && (n == 0 || tok.at > active.tokens[n-1].at), "nonmonotonic time")
			active.tokens = append(active.tokens, tok)
		case "STATS":
			check(active.stats == nil && len(active.tokens) > 0, "misplaced stats")
			active.stats = fields(p[1:])
		case "RESULT":
			if sim {
				v, e := strconv.Unquote(answer)
				if e != nil {
					panic(e)
				}
				active.answer = v
			}
			active.validate(fields(p[1:]))
			out = append(out, active)
			active = trace{}
		}
	}
	if e := s.Err(); e != nil {
		panic(e)
	}
	check(qemu == sim, "expected simulated=%v, got simulated=%v", sim, qemu)
	check(active.input == nil && len(out) > 0, "empty or incomplete file")
	return out
}
func read(name string, sim bool) []trace {
	f, e := os.Open(name)
	if e != nil {
		panic(e)
	}
	defer f.Close()
	return parse(f, name, sim)
}

// Leave the remainder explicit. Never scale partial times to 100%.
var stages = []string{"misc", "qkv", "attn", "out", "ff", "down", "head", "top"}

func phase(t trace, kind string) stats {
	check(!t.simulation && (kind == "p" || kind == "d"), "invalid board phase")
	key := "first_us"
	if kind == "d" {
		key = "decode_us"
	}
	s := stats{"all": t.need(key)}
	s["gap"] = s["all"]
	for _, k := range stages {
		s[k] = t.need(kind + "_" + k)
		s["gap"] -= s[k]
	}
	check(s["gap"] >= 0, "phase overlap, %s has gap of %d us", kind, s["gap"])
	s["ffn"] = s["ff"] + s["down"]
	s["attn_block"] = s["qkv"] + s["attn"] + s["out"]
	return s
}

func (m stats) add(other stats) {
	for k, v := range other {
		m[k] += v
	}
}

// Compare input, end condition and all emitted IDs before interpreting timings.
// The optional partial comparison is only for a prefix of the 512-token trace.
func match(a, b trace, partial bool) (next, bits int) {
	check(slices.Equal(a.input, b.input), "input changed")
	check((partial && len(a.tokens) < len(b.tokens)) ||
		(len(a.tokens) == len(b.tokens) && a.stats["eos"] == b.stats["eos"]), "output length/end changed")
	for i, u := range a.tokens {
		v := b.tokens[i]
		check(u.id == v.id, "output id changed at token %d (%d vs %d)", i+1, u.id, v.id)
		if u.next == v.next {
			next++
		}
		if u.next == v.next && u.logit == v.logit && u.second == v.second {
			bits++
		}
	}
	return
}
