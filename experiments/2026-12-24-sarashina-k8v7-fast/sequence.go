package main

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Profile the attention interval separately on QEMU F and on Pi Y.
// TOKEN fields include cumulative microseconds since the start of a query.
type step struct {
	elapsed, attention int64
	prediction         string
}

type query struct {
	tag, inputIds, text string
	board               bool
	temp                int64
	n, reused           int
	steps               []step
	skew, wallS, cpuS   float64
}

type shape struct {
	tag      string
	n, limit int
}

var shapes = []shape{
	{"short", 8, 8}, {"lake", 20, 8}, {"extend127", 127, 5}, {"extend511", 511, 5},
	{"extend1023", 1023, 5}, {"extend1535", 1535, 5}, {"limit", 2047, 1},
	{"repeat", 2047, 1}, {"edit1", 2040, 8}, {"edit2", 2040, 8}, {"edit3", 2040, 8}, {"return", 8, 8},
}

// The mailbox reports measured frequencies in Hz; the smoke run
// observed 999,998,000 despite the exact 1 GHz request. Allow 0.1%.
func nominal(hz, target int64) bool {
	return hz >= target-target/1000 && hz <= target+target/1000
}

func readSequence(path string, shapes []shape, standard bool) (string, []query) {
	var all []query
	var q *query
	var p row
	var last, wall int64
	var rejected, stats, done bool
	var ends int
	var priorCPU float64
	engine := "F"
	run := scan(path, func(line string, w []string) {
		switch w[0] {
		case "BOARD":
			check(q == nil && len(all) == 0 && !standard, "unexpected Pi header")
			engine = "Y"
		case "TRIAL":
			check(q == nil && len(all) < len(shapes), "bad request boundary")
			shape := shapes[len(all)]
			check(line == fmt.Sprintf("TRIAL tag=%s input=%d limit=%d", shape.tag, shape.n, shape.limit), "unexpected request %q", line)
			q = &query{tag: shape.tag, n: shape.n, reused: -1, board: engine == "Y"}
			last, wall, stats, done = 0, 0, false, false
		case "INPUT":
			check(q != nil && len(w) == q.n+1 && q.inputIds == "", "wrong input")
			q.inputIds = strings.Join(w[1:], " ")
		case "PREFIX":
			check(q != nil && q.reused < 0, "unexpected prefix")
			q.reused = int(number(w[1]))
			check(q.reused >= 0 && q.reused < q.n, "bad reused length")
		case "PROFILE":
			check(q != nil && q.inputIds != "" && q.reused >= 0 && !stats && p == nil && w[1] == engine && number(w[2]) == int64(len(q.steps)+1), "bad profile")
			p = fields(w[3:])
			_, inner := p["kv_qk"]
			batches := 1
			if len(q.steps) == 0 {
				batches = (q.n - q.reused + 15) / 16
			}
			check(!inner && p.get("frames") == int64(240*batches+25), "unexpected instrumentation or frame count")
			if q.board {
				check(p.get("calls") == p["frames"] && nominal(p.get("v3d"), 300000000) && p.get("cpu") == 0, "GPU at wrong clock or CPU fallback")
			} else {
				check(p.get("calls") == 0, "unexpected GPU calls")
			}
		case "TOKEN":
			check(q != nil && p != nil && len(w) == 7 && number(w[1]) == int64(len(q.steps)+1), "bad token")
			now := number(w[6])
			dt := now - last
			check(p.get("attention") > 0 && p["attention"] < dt, "invalid attention duration")
			for _, i := range []int{2, 4} {
				check(number(w[i]) >= 0, "invalid token id")
				raw, err := strconv.ParseUint(w[i+1], 16, 32)
				check(err == nil && len(w[i+1]) == 8 && raw&0x7f800000 != 0x7f800000, "invalid score")
			}
			q.steps = append(q.steps, step{dt, p["attention"], strings.Join(w[2:6], " ")})
			p, last = nil, now
		case "STATS":
			st := fields(w[1:])
			check(q != nil && p == nil && !stats && len(q.steps) > 0 && st.get("tokens") == int64(len(q.steps)) && len(q.steps) <= shapes[len(all)].limit, "wrong token count")
			check(st.get("total_us") == last && st.get("first_us") == q.steps[0].elapsed && st.get("decode_us") == last-q.steps[0].elapsed, "timers disagree")
			if q.board {
				check(nominal(st.get("run_arm"), 1000000000) && nominal(st.get("end_arm"), 1000000000) && nominal(st.get("idle_arm"), 700000000) && st.get("boost_error") == 0 && st.get("flags")&15 == 0, "unexpected Pi clock or flags")
				q.temp = st.get("temp_mc")
			}
			stats = true
		case "[done]":
			check((q != nil && stats && !done) || (q == nil && rejected && ends == 2), "unexpected terminator")
			done = true
			ends++
		case "RESULT":
			check(q != nil && stats && done && wall == 0, "bad result")
			for _, f := range w[1:] {
				if v, ok := strings.CutPrefix(f, "wall_us="); ok {
					wall = number(v)
					break
				}
			}
			_, q.text, _ = strings.Cut(line, " text=")
			check(wall > 0 && q.text != "", "missing host timing or result")
			q.skew = math.Abs(float64(wall-last)) / float64(wall)
			q.wallS = float64(wall) / 1e6
		case "PROCESS":
			check(q != nil && !q.board && wall > 0 && len(w) == 4 && q.tag == w[1] && q.cpuS == 0, "misplaced CPU time")
			begin, end := cpuSeconds(w[2]), cpuSeconds(w[3])
			check(end > begin && begin >= priorCPU, "invalid cumulative CPU time")
			q.cpuS = end - begin
			priorCPU = end
		case "SUMMARY":
			s := fields(w[1:])
			check(q != nil && wall > 0 && s.get("wall_us") == wall && s.get("input") == int64(q.n) && s.get("reused") == int64(q.reused) && s.get("outputs") == int64(len(q.steps)), "invalid summary")
			all = append(all, *q)
			q = nil
		case "ERROR":
			check(q == nil && line == "ERROR context" && len(all) == 2 && !rejected, "unexpected error: %s", line)
			rejected = true
		}
	})
	wantDone := len(shapes)
	if standard {
		wantDone++
	}
	check(!run.virtual && q == nil && len(all) == len(shapes) && ends == wantDone && rejected == standard, "incomplete sequence %s", path)
	for i, r := range all {
		want := 0
		check((r.cpuS > 0) == (priorCPU > 0), "partial CPU records")
		if (standard && i > 2 && i < len(all)-1) || (!standard && i > 0) {
			a, b := strings.Fields(all[i-1].inputIds), strings.Fields(r.inputIds)
			for want < len(a) && want < len(b)-1 && a[want] == b[want] {
				want++
			}
			if want < 2 {
				want = 0
			}
		}
		check(want == r.reused, "wrong prefix at %s", r.tag)
	}
	return run.image, all
}

func sequence(path string) (string, []query) {
	image, all := readSequence(path, shapes, true)
	for _, p := range [][2]int{{0, 11}, {6, 7}, {8, 9}, {8, 10}} {
		check(samePredictions(all[p[0]], all[p[1]]), "replay changed predictions")
	}
	return image, all
}

func samePredictions(a, b query) bool {
	return a.inputIds == b.inputIds && a.text == b.text && slices.EqualFunc(a.steps, b.steps, func(x, y step) bool { return x.prediction == y.prediction })
}

func reportSequence(basePath, fastPath string) {
	old, a := sequence(basePath)
	fast, b := sequence(fastPath)
	check(old != fast, "identical image IDs")
	count, excluded := 0, 0
	var maxSkew float64
	valid := make([]bool, len(a))
	for i, x := range a {
		y := b[i]
		check(x.tag == y.tag && x.reused == y.reused && samePredictions(x, y), "input, reuse, text, ID or score mismatch for %s", x.tag)
		count += len(x.steps)
		valid[i] = x.skew <= .01 && y.skew <= .01
		maxSkew = max(maxSkew, x.skew, y.skew)
		if !valid[i] {
			fmt.Printf("excluded timing %s skew_pct=%.5f,%.5f\n", x.tag, 100*x.skew, 100*y.skew)
			excluded++
		}
	}
	fmt.Printf("QEMU F %s -> %s. Matched %d predictions on %d requests, including both score bits and IDs; %d excluded timings. Max clock discrepancy %.5f%%.\n", old, fast, count, len(a), excluded, 100*maxSkew)
	fmt.Println("Per prediction in ms. The first prediction includes any new prefix processing. Ratio over pooled intervals. Last column changes only attention in the old budget (estimate).")
	fmt.Println("tag phase count total_base total_fast speedup attn_base attn_fast attn_saved_pct other_base other_fast base_tok_s fast_tok_s fixed_other_x")
	show := func(tag, phase string, from, to int) {
		var n int
		var ot, nt, oa, na float64
		for i := from; i <= to; i++ {
			if !valid[i] {
				return
			}
			x, y := a[i].steps, b[i].steps
			if phase == "first" {
				x, y = x[:1], y[:1]
			} else {
				x, y = x[1:], y[1:]
			}
			for j, v := range x {
				n++
				ot += float64(v.elapsed)
				oa += float64(v.attention)
				nt += float64(y[j].elapsed)
				na += float64(y[j].attention)
			}
		}
		if n == 0 {
			return
		}
		scale := 1e-3 / float64(n)
		fmt.Printf("%s %s %d %.3f %.3f %.5f %.3f %.3f %+.2f %.3f %.3f", tag, phase, n, ot*scale, nt*scale, ot/nt, oa*scale, na*scale, 100*(1-na/oa), (ot-oa)*scale, (nt-na)*scale)
		if phase == "first" {
			fmt.Print(" - -")
		} else {
			fmt.Printf(" %.5f %.5f", 1e6*float64(n)/ot, 1e6*float64(n)/nt)
		}
		fmt.Printf(" %.5f\n", ot/(ot-oa+na))
	}
	for i, q := range a {
		show(q.tag, "first", i, i)
		show(q.tag, "decode", i, i)
	}
	show("extend127-to-limit", "first", 2, 6)
	show("edit1-3", "decode", 8, 10)
	maxlen := len(valid)
	sums := func(name string, left, right int) {
		if left < 0 || right >= maxlen {
			panic("invalid interval")
		}
		var old, new, attnOld, attnNew float64
		var read, n int
		for i := left; i <= right; i++ {
			if !valid[i] {
				return
			}
			read += a[i].n - a[i].reused
			for j, s := range a[i].steps {
				n++
				old += float64(s.elapsed)
				new += float64(b[i].steps[j].elapsed)
				attnOld += float64(s.attention)
				attnNew += float64(b[i].steps[j].attention)
			}
		}
		fmt.Printf("TOTAL %s fresh_inputs=%d predictions=%d base_s=%.4f fast_s=%.4f speedup=%.5f attn_base_s=%.4f attn_fast_s=%.4f\n", name, read, n, old*1e-6, new*1e-6, old/new, attnOld*1e-6, attnNew*1e-6)
	}
	sums("extend127-to-limit", 2, 6)
	sums("edits", 8, 10)
	sums("all", 0, maxlen-1)
}
