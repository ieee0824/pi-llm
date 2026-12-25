package main

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Cost-only upper scenario, using the answer as an oracle. Never imported
// by firmware or used to create a draft, training examples or search files.
type pool map[int]bool

func vocab(file string, n int, fromEnd bool) pool {
	b, err := os.ReadFile(file)
	must(err)
	if fromEnd {
		b = b[len(b)-4*(n+1):] // exclude the final "other" class
	}
	p := pool{}
	for range n {
		tok := int(binary.LittleEndian.Uint32(b))
		require(tok < 151936 && !p[tok], "invalid vocab")
		p[tok] = true
		b = b[4:]
	}
	return p
}

// Include every possible Recent successor, not just the nearest one.
func viaHistory(hist []int, first, runner, want int) bool {
	if runner == want {
		return true
	}
	i := len(hist) - 1
	top, word := 0, -1
	for j := i - 1; j >= 0; j-- {
		if hist[j] != hist[i] {
			continue
		}
		if j >= first && i-j <= 128 && hist[j+1] == want {
			return true
		}
		n := 1
		for n <= j && n < 12 && hist[j-n] == hist[i-n] {
			n++
		}
		if n > top {
			top, word = n, hist[j+1]
		}
	}
	return word == want
}

type bounds struct {
	questions, steps int
	coverage, pairs  [4]int
}

// ranks[j] is the smallest set which could have proposed output j+1
// after seeing output j. Consume two steps when the proposal is correct.
func (b *bounds) record(ranks []int) {
	b.questions++
	b.steps += len(ranks)
	for k := range b.pairs {
		prev, now := 0, 0
		for j, rank := range ranks {
			candidate := now
			if j+1 < len(ranks) && rank <= k {
				b.coverage[k]++
				candidate = max(candidate, prev+1)
			}
			prev, now = now, candidate
		}
		b.pairs[k] += now
	}
}
func (b *bounds) add(file string, draft, frequent pool) {
	f, e := os.Open(file)
	must(e)
	defer f.Close()
	sc := bufio.NewScanner(f)
	var hist, ranks []int
	var first, runner int
	number := func(s string) int { x, e := strconv.Atoi(s); must(e); return x }
	for sc.Scan() {
		v := strings.Fields(sc.Text())
		if len(v) == 0 {
			continue
		}
		switch v[0] {
		case "INPUT":
			require(len(hist) == 0 && len(v) > 1, "input")
			for _, s := range v[1:] {
				hist = append(hist, number(s))
			}
			first = len(hist)
		case "TOKEN":
			require(first > 0 && len(v) == 7 && number(v[1]) == len(hist)-first+1, "token")
			id := number(v[2])
			if len(hist) > first {
				rank := 3
				switch {
				case viaHistory(hist, first, runner, id):
					rank = 0
				case draft[id]:
					rank = 1
				case frequent[id]:
					rank = 2
				}
				ranks = append(ranks, rank)
			}
			runner = number(v[4])
			hist = append(hist, id)
		case "STATS":
			require(first > 0 && len(ranks) > 0 && len(ranks) == len(hist)-first-1, "sequence")
			b.record(ranks)
			hist, ranks, first = nil, nil, 0
		case "FAULT", "ERROR":
			panic("incomplete trace")
		}
	}
	must(sc.Err())
	require(first == 0, "partial trace")
}
func writeOracle(w io.Writer, dir string) {
	const assets = "experiments/2026-12-25-qwen-10tps/assets/"
	draft, frequent := vocab(assets+"search-draft.bin", 1023, true), vocab(assets+"gate-6144.bin", 6144, false)
	c := readPrices(dir)
	var b bounds
	for _, file := range []string{"pair.log", "prior.log"} {
		b.add(filepath.Join(dir, file), draft, frequent)
	}
	require(b.questions == 5 && b.steps == c.n() && b.pairs[3] == c.slots, "wrong denominator")
	fmt.Fprintln(w, "pool\tsteps\teligible\tcovered\tmax_pairs\tsingles\ttotal_s\tpooled_tok_s\tms_over_budget\trequired_pair_ms")
	for i, label := range []string{"history_runner", "plus_draft1023", "plus_gate6144", "all"} {
		p := b.pairs[i]
		s := b.steps - 2*p
		u := float64(c.one) / float64(c.singles) * float64(s)
		t := u + float64(c.pair)/float64(c.passed)*float64(p)
		limit := float64(b.steps) * target * 1e3
		require(p > 0, "no eligible pair")
		fmt.Fprintf(w, "%s\t%d\t%d\t%d\t%d\t%d\t%.6f\t%.6f\t%+.3f\t%.6f\n", label, b.steps, b.steps-b.questions, b.coverage[i], p, s, t/1e6, float64(b.steps)*1e6/t, (t-limit)/1e3, (limit-u)/(1e3*float64(p)))
	}
}
