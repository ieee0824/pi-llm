package main

import (
	"fmt"
	"slices"
	"strings"
)

// Independent sessions with no prefix reuse. All comparisons are within
// one engine. Live is optional, paired with short-check or the prior
// version of the simulator image running the same four questions.
func summarizeIndependent(r run, trials, live []trial) {
	lengths, routes, prefix, rounds := []int{8, 10, 20, 17}, "AB", "q", 2
	switch r.mode {
	case "input-check":
		require(r.board && r.kind == "input", "requires the Pi input study")
		lengths, routes, prefix = []int{9, 18, 25, 56}, "ABCD", "i"
	case "short-check":
	case "short-live":
		routes, rounds = "L", 1
	case "gate-dev":
		lengths, routes, prefix = []int{12, 28}, "ABCDEFG", "g"
	case "gate-ABEF", "gate-ACEF", "gate-ADEF", "gate-ABEG", "gate-ACEG", "gate-ADEG":
		lengths, routes, prefix = []int{7, 13, 21, 52}, strings.TrimPrefix(r.mode, "gate-"), "g"
	default:
		panic(r.mode)
	}
	require(prefix != "g" || (r.board && r.kind == "gate"), "gate study requires a Pi")
	if len(live) > 0 {
		require((r.mode == "short-check" || r.kind == "prior") && len(live) == len(lengths), "invalid live sample")
	}
	fmt.Printf("kind=%s mode=%s image=%s board=%t\n", r.kind, r.mode, r.image, r.board)
	type totals struct {
		prepFirst, prep, hits                              int
		passTime                                           [2]int
		first, decode, gate, wait, low, high, async, count int
		byPass                                             [2]int
		questions                                          []int
		wins                                               int
	}
	byRoute := map[byte]*totals{}
	for i := range len(routes) {
		byRoute[routes[i]] = &totals{questions: make([]int, len(lengths))}
	}
	for i, n := range lengths {
		var ref trial
		for rep := 0; rep < rounds; rep++ {
			paired := map[byte]int{}
			for j := range len(routes) {
				k := j
				if rep == 1 {
					k = len(routes) - 1 - j
				}
				c := routes[k]
				tag := fmt.Sprintf("%s%d.%d%c", prefix, i+1, rep+1, c)
				require(len(trials) > 0, "missing %s", tag)
				t := trials[0]
				trials = trials[1:]
				require(t.tag == tag && t.n == n && t.limit == 8 && t.reuse == 0 && len(t.scores) > 1 && t.decode > 0, "incorrect trial %s", tag)
				if j == 0 && rep == 0 {
					ref = t
					if len(live) > 0 {
						l := live[i]
						require(l.tag == fmt.Sprintf("q%d.1L", i+1) && l.reuse == 0 && l.n == n && l.limit == 8 && equalOutput(t, l), "changed result in live question %d", i+1)
					}
				} else {
					require(equalOutput(t, ref), "changed result in %s", tag)
				}
				z := byRoute[c]
				z.first += t.first
				z.decode += t.decode
				z.byPass[rep] += t.decode
				z.gate += t.gate
				z.wait += t.wait
				z.prep += t.prep
				z.prepFirst += t.prepFirst
				z.hits += t.hits
				z.passTime[rep] += t.first + t.decode
				z.low += t.overlapLo
				z.high += t.overlapHi
				z.async += t.async
				z.count += len(t.scores) - 1
				z.questions[i] += t.first + t.decode
				paired[c] = t.decode
				fmt.Printf("%s n=%d out=%d first_ms=%.3f decode_ms=%.3f gate_ms=%.3f wait_ms=%.3f\n", t.tag, n, len(t.scores), float64(t.first)/1000, float64(t.decode)/1000, float64(t.gate)/1000, float64(t.wait)/1000)
			}
			for c, dt := range paired {
				if dt < paired[routes[0]] {
					byRoute[c].wins++
				}
			}
		}
	}
	require(len(trials) == 0, "extra trials")
	ref := byRoute[routes[0]]
	for i := range len(routes) {
		c := routes[i]
		z := byRoute[c]
		ms := func(v int) float64 { return float64(v) / 1000 }
		gain := func(v, u int) float64 { return 100 * (1 - float64(v)/float64(u)) }
		fmt.Printf("route=%c first_ms=%.3f decode_ms=%.3f total_ms=%.3f continuation=%d tok_s=%.5f wins=%d/%d decode_reduction=%.2f%% gate_ms=%.3f wait_ms=%.3f async_ms=%.3f overlap=%.3f..%.3f\n", c, ms(z.first), ms(z.decode), ms(z.first+z.decode), z.count, 1e6*float64(z.count)/float64(z.decode), z.wins, rounds*len(lengths), gain(z.decode, ref.decode), ms(z.gate), ms(z.wait), ms(z.async), ms(z.low), ms(z.high))
		if prefix == "i" {
			fmt.Printf("  prepare_ms=%.3f prep_initial_ms=%.3f prep_cont_ms=%.3f hits=%d total_reduction=%.3f%% pass_total_us=%v\n", ms(z.prepFirst+z.prep), ms(z.prepFirst), ms(z.prep), z.hits, gain(z.first+z.decode, ref.first+ref.decode), z.passTime)
		}
		fmt.Printf("  by_pass_decode_us=%v per_question_total_us=%v\n", z.byPass[:rounds], z.questions)
	}
	if len(live) > 0 {
		fmt.Println("shipping image matches all four questions")
	}
}

func equalOutput(a, b trial) bool {
	return a.input == b.input && a.text == b.text && slices.Equal(a.scores, b.scores)
}
