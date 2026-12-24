package main

import (
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Time spent up to token 1 includes the prompt. Every following token
// uses a single new query. Scores in TOKEN are raw FP32 bits in hex.
type trial struct {
	firstAttn, firstProjection, projection int
	prep, prepFirst, hits                  int
	tag, route, input, text                string
	n, reuse, limit, first, decode, wall   int
	scores                                 []string
	attention, cpu, unpack, wait           int
	gate, async, overlapLo, overlapHi      int
	runHz, endHz, idleHz, temp             int
}

func nominal(hz, target int) bool {
	return hz >= target-target/1000 && hz <= target+target/1000
}

func readTrials(r run, lines []string) []trial {
	var trials []trial
	var t *trial
	var route string
	var ticks []int
	var profiles int
	var stats, done, result bool
	var pieces []byte
	var piece, lastID int
	if strings.HasSuffix(r.mode, "-live") {
		route = "L"
	}
	for _, line := range lines {
		w := strings.Fields(line)
		if len(w) == 0 {
			continue
		}
		switch w[0] {
		case "KVROUTE":
			require(t == nil && len(w) == 2 && !strings.HasSuffix(r.mode, "-live"), "unexpected route")
			route = w[1]
		case "TRIAL":
			require(t == nil && route != "", "trial without route")
			f := parse(w[1:])
			t = &trial{tag: f["tag"], route: route, n: f.num("input"), limit: f.num("limit"), reuse: -1}
			require(strings.HasSuffix(t.tag, route), "incorrect route: %s", t.tag)
			ticks = nil
			profiles, stats, done, result = 0, false, false, false
			pieces, piece, lastID = nil, 0, -1
		case "INPUT":
			require(t != nil && len(w) == t.n+1 && t.input == "" && t.n+t.limit <= 2048 && t.n >= 4 && w[1] == "9" && w[t.n-1] == "2" && w[t.n] == "8", "bad input")
			for _, v := range w[1:] {
				require(integer(v) < 102400, "bad input ID")
			}
			t.input = line
		case "PREFIX":
			require(t != nil && len(w) == 2 && t.reuse == -1, "bad prefix")
			t.reuse = integer(w[1])
		case "PROFILE":
			profiles++
			require(t != nil && t.reuse >= 0 && t.reuse < t.n && !stats && piece == len(ticks) && len(w) > 3 && profiles == len(ticks)+1 && integer(w[2]) == profiles, "bad profile sequence")
			f := parse(w[3:])
			if r.board {
				require(w[1] == "Y" && f.num("cpu") == 0 && f.num("calls") == f.num("frames"), "expected QPU without CPU fallback")
				require(nominal(f.num("v3d"), 300_000_000), "unexpected QPU clock")
			} else {
				require(w[1] == "F" && f.num("calls") == 0 && f.num("cpu") > 0, "expected CPU only")
			}
			batches := 1
			if profiles == 1 {
				batches = (t.n - t.reuse + 15) / 16
			}
			require(f.num("frames") == 240*batches+25, "wrong frame count")
			if r.mode == "input-check" {
				idx := strings.Index("ABCD", route)
				require(idx >= 0 && len(route) == 1, "bad input route")
				want := [4]int{0, 48*batches + 24, 96*batches + 24, 120*batches + 24}
				require(f.num("input_hits") == want[idx], "bad reuse count in %s", t.tag)
				t.hits += want[idx]
			}
			// F moves coefficient unpacking into the dot product. Compare
			// both timers together, excluding the nested embedding timer.
			projection := f.num("unpack") - f.num("embed") + f.num("cpu")
			require(f.num("unpack") >= f.num("embed"), "bad embedding timer")
			if profiles == 1 {
				t.prepFirst = f.num("prep")
				t.firstAttn = f.num("attention")
				t.firstProjection = projection
			} else {
				t.prep += f.num("prep")
				t.projection += projection
			}
			async := f["gate_jobs"] != ""
			// In the deployed Pi build the selector is absent. Job counts
			// still tell us that the intended schedule actually ran.
			wantAsync := r.board && (r.mode == "input-check" || r.kind == "pi" ||
				(strings.HasPrefix(r.mode, "gate-") && (route == "F" || route == "G")))
			require(async == wantAsync, "bad gate route for %s", t.tag)
			if async {
				require(f.num("gate_jobs") == 24*batches && f.num("gate_lo") <= f.num("gate_hi") && f.num("gate_hi") <= f.num("gate_async") && f.num("gate_async") <= f.num("gate"), "bad overlap")
				if profiles > 1 {
					t.async += f.num("gate_async")
					t.overlapLo += f.num("gate_lo")
					t.overlapHi += f.num("gate_hi")
				}
			}
			if profiles > 1 {
				t.gate += f.num("gate")
				t.attention += f.num("attention")
				t.cpu += f.num("cpu")
				t.unpack += f.num("unpack")
				t.wait += f.num("wait")
			}
		case "TOKEN":
			require(t != nil && len(w) == 7 && len(ticks)+1 == profiles && integer(w[1]) == profiles, "bad token")
			lastID = integer(w[2])
			require(lastID < 102400 && integer(w[4]) < 102400 && w[2] != w[4], "bad generated ID")
			for _, h := range []string{w[3], w[5]} {
				bits, err := strconv.ParseUint(h, 16, 32)
				require(err == nil && len(h) == 8 && bits&0x7f800000 != 0x7f800000, "bad score")
			}
			t.scores = append(t.scores, strings.Join(w[2:6], " "))
			ticks = append(ticks, integer(w[6]))
		case "PIECE":
			piece++
			require(t != nil && len(w) == 4 && piece == len(ticks) && integer(w[1]) == piece && integer(w[2]) == lastID, "bad token piece")
			if lastID == 2 {
				require(w[3] == "-", "nonempty EOS")
			} else {
				buf, err := hex.DecodeString(w[3])
				require(err == nil && len(buf) > 0 && len(buf) <= 24, "bad piece encoding")
				pieces = append(pieces, buf...)
			}
		case "TEXT":
			require(t != nil && piece == profiles && t.text == "" && strings.HasPrefix(line, "TEXT "), "unexpected output")
			raw := strings.TrimPrefix(line, "TEXT ")
			for _, b := range pieces {
				if strings.HasPrefix(raw, "\\x") {
					require(len(raw) >= 4 && strings.EqualFold(raw[2:4], fmt.Sprintf("%02x", b)), "bad escaped output")
					raw = raw[4:]
				} else {
					require(len(raw) > 0 && raw[0] == b, "piece and text differ")
					raw = raw[1:]
				}
			}
			require(raw == "", "trailing output")
			t.text = line
		case "STATS":
			f := parse(w[1:])
			require(t != nil && !stats && t.input != "" && t.reuse >= 0 && t.text != "" && len(ticks) == profiles && profiles > 0 && profiles <= t.limit && profiles == f.num("tokens"), "incomplete generation")
			require(ticks[0] > 0 && ticks[0] == f.num("first_us") && ticks[profiles-1] == f.num("total_us") && f.num("first_us")+f.num("decode_us") == f.num("total_us") && slices.IsSorted(ticks), "bad token timing")
			require((f.num("eos") == 1 && lastID == 2) || (f.num("eos") == 0 && lastID != 2 && profiles == t.limit), "early stop")
			if r.board {
				t.runHz, t.endHz, t.idleHz, t.temp = f.num("run_arm"), f.num("end_arm"), f.num("idle_arm"), f.num("temp_mc")
				require(f.num("boost_error") == 0 && f.num("flags")&15 == 0 && nominal(t.runHz, 1_000_000_000) && nominal(t.endHz, 1_000_000_000) && nominal(t.idleHz, 700_000_000), "bad clock state")
			}
			t.first, t.decode = f.num("first_us"), f.num("decode_us")
			stats = true
		case "[done]":
			require(stats && !done, "unexpected completion")
			done = true
		case "RESULT":
			fields, quoted, ok := strings.Cut(line, " text=")
			txt, err := strconv.Unquote(quoted)
			require(t != nil && done && !result && ok && err == nil && txt == strings.ToValidUTF8(string(pieces), "�"), "bad displayed result")
			f := parse(strings.Fields(fields)[1:])
			require(f.num("tokens") == piece && f.num("first_us") == t.first && f.num("decode_us") == t.decode && f.num("total_us") == t.first+t.decode, "bad result timings")
			t.wall = f.num("wall_us")
			result = true
		case "SUMMARY":
			f := parse(w[1:])
			require(t != nil && done && result && f.num("wall_us") == t.wall && f.num("input") == t.n && f.num("reused") == t.reuse && f.num("outputs") == len(ticks), "summary mismatch")
			trials = append(trials, *t)
			t = nil
		}
	}
	require(t == nil, "missing summary")
	if r.board && len(trials) > 0 {
		var hz, idle, temp []int
		for _, v := range trials {
			hz = append(hz, v.runHz, v.endHz)
			idle = append(idle, v.idleHz)
			temp = append(temp, v.temp)
		}
		fmt.Printf("Arm_Hz=%d..%d idle_Hz=%d..%d temp_mC=%d..%d\n", slices.Min(hz), slices.Max(hz), slices.Min(idle), slices.Max(idle), slices.Min(temp), slices.Max(temp))
	}
	return trials
}

func summarizeFull(r run, lines []string) map[int]trial {
	trials := readTrials(r, lines)
	var previous []string
	reference := map[int]trial{}
	next := func(tag string, n, limit int, reset bool) trial {
		require(len(trials) > 0, "missing %s", tag)
		t := trials[0]
		trials = trials[1:]
		require(t.tag == tag && t.n == n && t.limit == limit, "unexpected request %s, want %s", t.tag, tag)
		if reset {
			previous = nil
		}
		ids := strings.Fields(t.input)[1:]
		k := 0
		for k < len(previous) && k+1 < len(ids) && ids[k] == previous[k] {
			k++
		}
		if k < 2 {
			k = 0
		}
		require(k == t.reuse, "expected %d reused positions in %s", k, tag)
		previous = ids
		if x, ok := reference[n]; ok {
			require(equalOutput(t, x), "changed input, text or logits for %s", tag)
		} else {
			reference[n] = t
		}
		fmt.Printf("%-10s n=%4d reused=%4d generated=%d first_ms=%10.3f decode_ms=%10.3f wall_ms=%10.3f\n", tag, n, t.reuse, len(t.scores), float64(t.first)/1000, float64(t.decode)/1000, float64(t.wall)/1000)
		return t
	}
	fmt.Printf("kind=%s mode=%s board=%t image=%s\n", r.kind, r.mode, r.board, r.image)
	routes := "AB"
	if !r.board {
		routes = "ABC"
	}
	if r.mode == "full-live" {
		routes = "L"
	}
	staged := strings.TrimSuffix(routes, "C")
	limit := 8
	if r.mode == "full-smoke" {
		limit = 2
	}
	for _, c := range routes {
		next("short"+string(c), 14, limit, true)
	}
	if limit == 2 {
		require(len(trials) == 0, "extra smoke request")
		return reference
	}
	for _, c := range staged {
		total, attn, projection := 0, 0, 0
		for i, n := range []int{511, 1023, 1535, 2040} {
			l := 1
			if n == 2040 {
				l = 8
			}
			t := next(fmt.Sprintf("grow%d%c", n, c), n, l, i == 0)
			total += t.first
			if !r.board {
				attn += t.firstAttn
				projection += t.firstProjection
				fmt.Printf("prefill %c n=%d projection_ms=%.3f attention_ms=%.3f\n", c, n, float64(t.firstProjection)/1000, float64(t.firstAttn)/1000)
			}
		}
		fmt.Printf("staged %c first_ms=%.3f\n", c, float64(total)/1000)
		if !r.board {
			fmt.Printf("prefill %c total projection_ms=%.3f attention_ms=%.3f remainder_ms=%.3f\n",
				c, float64(projection)/1000, float64(attn)/1000, float64(total-projection-attn)/1000)
		}
	}
	orders := []string{"AB", "BA", "AB", "BA", "AB", "BA"}
	if !r.board {
		orders = []string{"ABC", "CBA", "BCA", "ACB", "CAB", "BAC"}
	}
	if r.mode == "full-live" {
		orders = []string{"L", "L", "L", "L", "L", "L"}
	}
	type times struct{ first, decode, attention, projection, unpack, cpu, wait []int }
	byRoute := map[rune]*times{}
	for _, c := range routes {
		byRoute[c] = &times{}
	}
	count := len(reference[2040].scores) - 1
	require(count > 0, "missing continuation")
	for i, order := range orders {
		for _, c := range order {
			t := next(fmt.Sprintf("pair%d%c", i+1, c), 2040, 8, false)
			require(t.reuse == 2039 && t.decode > 0, "no matched continuation")
			s := byRoute[c]
			s.first = append(s.first, t.first)
			s.decode = append(s.decode, t.decode)
			s.attention = append(s.attention, t.attention)
			s.projection = append(s.projection, t.projection)
			s.unpack = append(s.unpack, t.unpack)
			s.cpu = append(s.cpu, t.cpu)
			s.wait = append(s.wait, t.wait)
		}
	}
	for _, c := range staged {
		next("limit"+string(c), 2047, 1, false)
	}
	next("return"+staged[len(staged)-1:], 14, 8, true)
	require(len(trials) == 0, "extra requests")
	for _, c := range routes {
		s := byRoute[c]
		ref := byRoute[rune(routes[0])].decode
		wins := 0
		for j, v := range s.decode {
			if v < ref[j] {
				wins++
			}
		}
		ms := func(x []int) float64 { return median(x) / float64(count) / 1000 }
		if !r.board {
			fmt.Printf("projection %c ms_per_tok=%.3f\n", c, ms(s.projection))
		}
		fmt.Printf("route=%c first_ms=%.3f continuation=%d ms_per_tok=%.3f range=%.3f..%.3f tok_s=%.5f reduction=%.2f%% wins=%d/6 attention_ms=%.3f unpack_ms=%.3f cpu_ms=%.3f wait_ms=%.3f\n", c, median(s.first)/1000, count, ms(s.decode), float64(slices.Min(s.decode))/float64(count)/1000, float64(slices.Max(s.decode))/float64(count)/1000, 1000/ms(s.decode), 100*(1-ms(s.decode)/ms(ref)), wins, ms(s.attention), ms(s.unpack), ms(s.cpu), ms(s.wait))
	}
	// Compare the CPU-only projection change at a fixed Attention
	// implementation too. Each index still refers to the same round.
	for _, pair := range []string{"AB", "AC", "CB"} {
		ref, candidate := byRoute[rune(pair[0])], byRoute[rune(pair[1])]
		if ref == nil || candidate == nil {
			continue
		}
		var delta []float64
		wins := 0
		for i, x := range candidate.decode {
			delta = append(delta, 100*(1-float64(x)/float64(ref.decode[i])))
			if x < ref.decode[i] {
				wins++
			}
		}
		fmt.Printf("paired %c->%c time_reduction_pct=%.3f range=%.3f..%.3f wins=%d/%d\n",
			pair[0], pair[1], median(delta), slices.Min(delta), slices.Max(delta), wins, len(delta))
	}
	return reference
}
