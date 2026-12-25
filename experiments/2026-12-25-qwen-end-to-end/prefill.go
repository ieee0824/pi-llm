package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
)

// Independent LCP, capped so that at least one position is recomputed.
func common(a, b []int64) int {
	n := 0
	for n < len(a) && n+1 < len(b) && a[n] == b[n] {
		n++
	}
	if n < 2 {
		return 0
	}
	return n
}
func chunks(n, cached int) []int {
	var out []int
	for i := cached; i < n; i += 16 {
		out = append(out, min(i+16, n))
	}
	return out
}
func layout(n int) (width, pad int) {
	// qinput.h q_use_quad with SARA_QUAD_MIN=9. Concerns the Q4 matrix
	// path only. Attention and the output head do not obey this rule.
	check(n > 0, "empty prompt")
	k := (n-1)%16 + 1
	switch k {
	case 1:
		width = 1
	case 2, 5, 6:
		width = 2
	default:
		width = 4
	}
	return width, (width - k%width) % width
}

func simulated(dir string) []trace {
	return simset(dir, "prefix", 4)
}
func simset(dir, name string, expected int) []trace {
	off := read(filepath.Join(dir, "fresh.log"), true)
	on := read(filepath.Join(dir, "reuse.log"), true)
	check(len(off) == expected && len(on) == expected, "QEMU trial count")
	row(name, "case", "inputs", "reuse", "fresh_chunks", "reuse_chunks", "tokens", "eos", "top1", "top2", "both_scores", "answer")
	var last []int64
	for i, t := range on {
		n := len(t.input)
		reused := common(last, t.input)
		check(t.image != "" && t.image == off[i].image, "QEMU image changed")
		check(off[i].prefix == -1 && reused == t.prefix && (i == 0 || reused >= 2), "unexpected QEMU prefix for %d", i)
		check(slices.Equal(off[i].chunks, chunks(n, 0)) && slices.Equal(t.chunks, chunks(n, reused)), "QEMU prefill chunks for %d", i)
		r, b := match(off[i], t, false)
		check(b == len(t.tokens), "simulated top two or scores changed")
		check(len(t.tokens) == 3 || t.need("eos") == 1, "early exit")
		check(off[i].answer == t.answer, "text mismatch")
		row(name, i+1, n, reused, fmt.Sprint(off[i].chunks), fmt.Sprint(t.chunks), len(t.tokens), t.stats["eos"], len(t.tokens), r, b, strconv.Quote(t.answer))
		last = t.input
	}
	if name == "suffix" {
		check(on[1].prefix > 24 && on[0].answer != on[1].answer, "insensitive to input suffix")
	}
	return on
}

func prefill(name string, ts []trace) {
	var prior []int64
	for i, t := range ts {
		n := len(t.input)
		check(t.prefix < 0 && slices.Equal(t.chunks, chunks(n, 0)), "unexpected prefill trace for %s %d", name, i)
		width, pad := layout(n)
		p := phase(t, "p")
		row("prefill", name, i+1, n, len(t.chunks), (n-1)%16+1, width, pad, p["all"], ms(p["all"], int64(n)), p["ffn"], p["attn"], p["qkv"]+p["out"], common(prior, t.input))
		prior = t.input
	}
}

func repeatability() {
	row("prefill", "case", "prompt_no", "inputs", "chunks", "last", "group", "q4_pad", "first_us", "ms_input", "ffn_us", "attn_us", "proj_us", "hypothetical_reuse")
	prefill("read2", five("read2"))
	prefill("trio-5", five("trio"))
	cross := board(previous+"trio-cross", 12)
	prefill("trio-cross", cross)
	parts("trio-cross", cross)
	row("replicates", "case", "trial", "id", "inputs", "first_us", "decode_us", "tok_s", "proposed", "verified", "head_us", "temp_mc", "next_vs_trio", "bits_vs_trio")
	base := board(previous+"trio-confirm3", 12)
	for _, name := range []string{"trio", "trio-recall"} {
		ts := board(previous+name+"-confirm3", 12)
		parts(name+"-confirm3", ts)
		for i, t := range ts {
			j := slices.IndexFunc(base[:4], func(v trace) bool { return slices.Equal(v.input, t.input) })
			check(j == (i+i/4)%4, "unrecognized order %s turn %d", name, i+1)
			match(ts[j], t, false)
			next, bits := match(base[j], t, false)
			row("replicates", name, i/4+1, j+1, len(t.input), t.need("first_us"), t.need("decode_us"), rate(t.need("tokens")-1, t.need("decode_us")), t.need("proposed"), t.need("verified"), t.need("d_head"), t.need("temp_mc"), next, bits)
		}
	}
	greedy := board(previous+"trio-repeat", 2)
	sample := board(previous+"trio-sample42", 2)
	ref := five("trio")[0]
	row("repeat", "case", "run", "prefix", "inputs", "tokens", "first_us", "decode_us", "total_us", "head_us", "top_us", "top2_vs_fresh", "bits_vs_fresh")
	for i, ts := range [][]trace{greedy, sample} {
		name := []string{"greedy", "sample42"}[i]
		for j, t := range ts {
			check(slices.Equal(ref.input, t.input) && t.prefix == j*(len(t.input)-1), "repeated trace mismatch")
			r, b := match(ts[0], t, false)
			parts("trio-"+name+fmt.Sprint(j+1), []trace{t})
			row("repeat", name, j+1, t.prefix, len(t.input), len(t.tokens), t.need("first_us"), t.need("decode_us"), t.need("total_us"), t.need("d_head"), t.need("d_top"), r, b)
		}
	}
}
