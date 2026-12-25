//go:build qwenstudy

// Independent prompts, frozen before evaluation. No Pi or SD operations.
package main

import (
	"crypto/sha256"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
)

type replayPrices struct{ a, b, c, overhead int }

func (b causalBill) total(p replayPrices) int {
	return p.a*b.one + p.b*b.two + p.c*b.three + p.overhead*b.attempt
}
func (b *causalBill) add(z causalBill) {
	b.one += z.one
	b.two += z.two
	b.three += z.three
	b.hits1 += z.hits1
	b.hits2 += z.hits2
	b.attempt += z.attempt
	b.n += z.n
}

func macConfirm() {
	const path = "experiments/2026-12-25-qwen-15tps/mac-check.txt"
	raw := read(path)
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	if hash != "d75d85688ead37fa21314a142e05b40861285bf55cdfead33a21235c70954868" {
		panic("unexpected test file")
	}
	prompts := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(prompts) != 32 {
		panic("queries")
	}
	tok := tokenizer()
	taken := map[string]bool{}
	for _, set := range [][]string{teacherPrompts(), morePrompts(), broadPrompts(), routePrompts()} {
		for _, s := range set {
			taken[fmt.Sprint(tok.Prompt(s))] = true
		}
	}
	// Compare against the existing developer inputs, never the separate
	// hardware confirmation prompts.
	var dev []sample
	load("dev", &dev)
	for _, s := range dev {
		taken[fmt.Sprint(s.IDs[:len(s.IDs)-s.Tail])] = true
	}
	for _, s := range prompts {
		key := fmt.Sprint(tok.Prompt(s))
		if taken[key] {
			panic("prompt overlap")
		}
		taken[key] = true
	}
	fmt.Printf("unique prompts=%d SHA256=%s, limit=128, model QW41 C, greedy Mac full vocab\n", len(prompts), hash)
	simple, neural := fitCausal(false), fitCausal(true)
	qwen := model()
	checkRows(qwen, tok)
	samples := generate(qwen, tok, prompts, 128)
	var results [32][3]causalBill
	var merged [5][3]causalBill
	primary := replayPrices{100000, 130000, 160000, 5000}
	for i, s := range samples {
		if !slices.Equal(s.IDs[:len(s.IDs)-s.Tail], tok.Prompt(prompts[i])) ||
			!slices.Equal(s.Top, s.IDs[len(s.IDs)-s.Tail:]) || s.Tail < 2 || s.Tail > 128 {
			panic("incomplete answer")
		}
		a, b := simple(s), neural(s)
		if len(a) != s.Tail-1 || len(b) != len(a) {
			panic("length")
		}
		for j := range a {
			if a[j].draft.one != b[j].draft.one || a[j].expected != s.Top[j+1] || b[j].expected != s.Top[j+1] {
				panic("different first proposal or label")
			}
		}
		result := &results[i]
		result[0].replay(a, 2)
		result[1].replay(a, .4)
		result[2].replay(b, .4)
		fmt.Printf("prompt=%02d n=%d us=%d/%d/%d ids_sha256=%x\n", i+1, s.Tail-1, result[0].total(primary), result[1].total(primary), result[2].total(primary), sha256.Sum256([]byte(fmt.Sprint(s.Top))))
		for _, which := range []int{0, 1 + i%2, 3 + i/16} {
			for k, z := range result {
				merged[which][k].add(z)
			}
		}
	}
	for _, p := range []replayPrices{primary, {100000, 130000, 160000, 0}, {100000, 130000, 193000, 5000}, {singleUS, hitUS, 218354, 5000}} {
		fmt.Printf("scenario %d/%d/%d +%d per eligible proposal. All rates modeled, exclude prefill.\n", p.a, p.b, p.c, p.overhead)
		for i, group := range merged {
			for j, b := range group {
				fmt.Printf("%-8s %s n=%d single=%d pair=%d triple=%d hit1=%d hit2=%d attempts=%d predicted_tps=%.5f\n", []string{"all", "English", "Japanese", "code", "prose"}[i], []string{"T0", "T1", "V1"}[j], b.n, b.one, b.two, b.three, b.hits1, b.hits2, b.attempt, float64(b.n)*1e6/float64(b.total(p)))
			}
		}
	}
	gen := rand.New(rand.NewPCG(1215, 32))
	var ratios [2][]float64
	for range 10000 {
		var cost [3]int
		for range 16 {
			id := gen.IntN(16)
			for j := range 3 {
				cost[j] += results[2*id][j].total(primary) + results[2*id+1][j].total(primary)
			}
		}
		for i := range 2 {
			ratios[i] = append(ratios[i], float64(cost[i])/float64(cost[2]))
		}
	}
	for i, z := range ratios {
		slices.Sort(z)
		fmt.Printf("V1/T%d primary speed ratio=%.5f paired bootstrap 95%%=[%.5f,%.5f]\n", i, float64(merged[0][i].total(primary))/float64(merged[0][2].total(primary)), z[249], z[9749])
	}
}
