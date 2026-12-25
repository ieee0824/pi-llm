//go:build qwenstudy

// Causal second draft. This code replays already generated target answers.
// The oracle in depth.go is never called when making decisions here.
package main

import (
	"cmp"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
)

type lastTwo [2]int
type following struct {
	seen map[int]int
	ids  []int
	n    int
}
type followTable map[lastTwo]*following

func buildFollow(rows [4][]sample, omit int) followTable {
	c := followTable{}
	for fold, group := range rows {
		if fold == omit {
			continue
		}
		for _, s := range group {
			seq := s.IDs[len(s.IDs)-s.Tail:]
			for j := 1; j < len(seq); j++ {
				for n := 1; n <= min(2, j); n++ {
					key := lastTwo{-1, seq[j-1]}
					if n == 2 {
						key[0] = seq[j-2]
					}
					if c[key] == nil {
						c[key] = &following{seen: map[int]int{}}
					}
					f := c[key]
					f.n++
					f.seen[seq[j]]++
				}
			}
		}
	}
	for _, f := range c {
		for word := range f.seen {
			f.ids = append(f.ids, word)
		}
		slices.SortFunc(f.ids, func(a, b int) int {
			if f.seen[b] != f.seen[a] {
				return cmp.Compare(f.seen[b], f.seen[a])
			}
			return a - b
		})
		f.ids = f.ids[:min(4, len(f.ids))]
	}
	return c
}

type nextPair struct {
	one, two int
	joint    float64
}

func chooseFirst(opts []nextChoice, wire []byte) (int, float64) {
	first := choosePrice(opts, wire)
	if first < 0 {
		return -1, 0
	}
	for _, v := range opts {
		if v.id != first {
			continue
		}
		z := math.Float32frombits(binary.LittleEndian.Uint32(wire[:4]))
		for j, x := range v.f {
			z += float32(x * math.Float32frombits(binary.LittleEndian.Uint32(wire[4+4*j:])))
		}
		if z <= 0 {
			panic("confidence")
		}
		return first, 1 / (1 + math.Exp(-float64(z)))
	}
	panic("missing first")
}

// Inputs end at the last committed token plus a hypothetical first choice.
// No runner from the following step and no view past the prefix capacity.
func followers(table followTable, pre []int, first int, hint hintChoice) []nextChoice {
	if first < 0 || len(pre) == 0 {
		return nil
	}
	last := pre[len(pre)-1]
	keys := [2]*following{table[lastTwo{-1, first}], table[lastTwo{last, first}]}
	var candidates []int
	for _, f := range keys {
		if f != nil {
			candidates = append(candidates, f.ids...)
		}
	}
	type hist struct{ n, lag, best int }
	copies := map[int]hist{}
	matches, longest := 0, 0
	for j := len(pre) - 2; j >= 0; j-- {
		if pre[j] != first {
			continue
		}
		n := 1
		for n <= j && n < 12 && pre[j-n] == pre[len(pre)-n] {
			n++
		}
		id := pre[j+1]
		h := copies[id]
		if h.n == 0 {
			candidates = append(candidates, id)
			h.lag = len(pre) - j
		}
		h.n++
		h.best = max(n, h.best)
		copies[id] = h
		matches++
		longest = max(n, longest)
	}
	if hint.scores != nil {
		candidates = append(candidates, hint.top)
	}
	var out []nextChoice
	for i, id := range candidates {
		if id >= 151643 || slices.Contains(candidates[:i], id) {
			continue
		}
		h := copies[id]
		f := []float32{flag01(id == last), flag01(id == first), flag01(h.n > 0), float32(min(h.n, 5)), float32(h.n) / float32(max(1, matches)), flag01(h.lag > 0 && h.lag <= 12), float32(h.best), flag01(h.best >= 2), flag01(h.best >= 3), flag01(h.best > 0 && h.best == longest), float32(min(longest, 5))}
		for _, d := range keys {
			freq, total, rank := 0, 0, -1
			if d != nil {
				freq = d.seen[id]
				total = d.n
				rank = slices.Index(d.ids, id)
			}
			prob := float32(freq) / float32(max(1, total))
			f = append(f, prob, prob*prob, flag01(rank == 0), flag01(rank > 0), float32(math.Log1p(float64(freq))), float32(math.Log1p(float64(total))), flag01(freq == 1))
		}
		if hint.scores != nil {
			k, ok := hint.ids[id]
			var p float32
			if ok {
				p = hint.scores[k]
			}
			peak := hint.scores[hint.ids[hint.top]]
			other := hint.scores[outD-1]
			f = append(f, p, p*p, peak, other, flag01(id == hint.top), flag01(!ok), flag01(!ok)*other)
		}
		out = append(out, nextChoice{id, f})
	}
	return out
}

func chooseFollow(table followTable, pre []int, first int, p1 float64, fit riskFit, hint hintChoice) nextPair {
	p := nextPair{first, -1, 0}
	for _, r := range followers(table, pre, first, hint) {
		joint := p1 / (1 + math.Exp(-fit.score(r.f)))
		if joint > p.joint {
			p.two = r.id
			p.joint = joint
		}
	}
	return p
}

type causalMark struct {
	draft    nextPair
	expected int
}
type causalBill struct{ one, two, three, hits1, hits2, attempt, n int }

func (b *causalBill) replay(seq []causalMark, cut float64) {
	b.n += len(seq)
	for j := 0; j < len(seq); {
		guess := seq[j].draft
		if guess.one < 0 || j+1 >= len(seq) {
			b.one++
			j++
			continue
		}
		eligible := j+2 < len(seq) && cut <= 1
		if eligible {
			b.attempt++
		}
		third := eligible && guess.two >= 0 && guess.joint >= cut
		if third {
			b.three++
		} else {
			b.two++
		}
		ok := seq[j].expected == guess.one
		j++
		if ok {
			b.hits1++
			if third && seq[j].expected == guess.two {
				b.hits2++
				j++
			}
			j++
		}
	}
	if b.one+b.two+b.three+b.hits1+b.hits2 != b.n {
		panic("uncommitted output")
	}
}
func (b causalBill) tps(t, extra int) float64 {
	us := b.one*100000 + b.two*130000 + b.three*t + b.attempt*extra
	return float64(b.n) * 1e6 / float64(us)
}
func fitCausal(useHint bool) func(sample) []causalMark {
	wire := read(studyDir + "/assets/route.bin")
	net, blob := proposalEval("broad6-top2-more-8-512")
	var head followNet
	idx := map[int]int{}
	if useHint {
		head = readHead(read(hintOut))
		for j, id := range net.Out[:outD-1] {
			idx[id] = j
		}
	}
	var training [4][]sample
	for i := range training {
		load(routeShard(i), &training[i])
	}
	if useHint {
		hintInvariance(head, net, blob, wire, idx, training[0][0])
	}
	var data []screenDatum
	for fold, group := range training {
		table := buildFollow(training, fold)
		for _, s := range group {
			seq := routeRows(&net, nil, blob, s, 3)
			hints := head.hints(net, blob, s, wire, seq, idx)
			for j, e := range seq {
				if j+2 >= len(seq) {
					continue
				}
				first, _ := chooseFirst(e.proposals, wire)
				if first < 0 || first != e.expected {
					continue
				}
				end := len(s.IDs) - s.Tail + j + 1
				for _, r := range followers(table, s.IDs[:end:end], first, hints[j]) {
					data = append(data, screenDatum{r.f, r.id == seq[j+1].expected, false})
				}
			}
		}
	}
	use := make([]int, len(data[0].scores))
	for i := range use {
		use[i] = i
	}
	fit := fitRisk(data, use, 1)
	table := buildFollow(training, -1)
	fmt.Printf("training=4-fold answers=256 candidate_rows=%d keys=%d features=%d\n", len(data), len(table), len(use))
	return func(s sample) []causalMark {
		events := routeRows(&net, nil, blob, s, 3)
		hints := head.hints(net, blob, s, wire, events, idx)
		seq := make([]causalMark, len(events))
		for j, e := range events {
			first, p := chooseFirst(e.proposals, wire)
			end := len(s.IDs) - s.Tail + j + 1
			guess := chooseFollow(table, s.IDs[:end:end], first, p, fit, hints[j])
			seq[j] = causalMark{guess, e.expected}
		}

		return seq
	}
}

func causalStudy(useHint bool) {
	predict := fitCausal(useHint)
	kind := "T"
	if useHint {
		kind = "V"
	}
	fmt.Println("prices us=100000/130000/{160000,193000,218354}. extra 5000 us per eligible first proposal, including skipped triples")
	sets := testGroups()
	groups := [5][][]causalMark{}
	for g, group := range sets {
		for _, s := range group {
			seq := predict(s)
			idx := max(0, g-1)
			groups[idx] = append(groups[idx], seq)
			if idx >= 2 {
				groups[4] = append(groups[4], seq)
			}
		}
	}
	for g, group := range groups {
		fmt.Println([]string{"dev5", "LRU512", "valid", "broad6", "sum"}[g])
		for i, cut := range []float64{2, .4, .6, .8} {
			var b causalBill
			for _, seq := range group {
				b.replay(seq, cut)
			}
			if b.n != []int{263, 511, 6234, 7247, 13481}[g] {
				panic("sample count")
			}
			if i == 0 && g == 4 && (b.hits1 != 4927 || b.two != 5687 || b.one != 2867) {
				panic("mismatched old route")
			}
			ms := "-"
			if b.three > 0 {
				ms = fmt.Sprintf("%.3f", (float64(b.n)/15*1000-float64(b.one*100+b.two*130))/float64(b.three))
			}
			fmt.Printf("%s%d n=%d counts=%d/%d/%d hit1=%d hit2=%d asked=%d max3_ms=%s", kind, i, b.n, b.one, b.two, b.three, b.hits1, b.hits2, b.attempt, ms)
			for _, price := range []int{160000, 193000, 218354} {
				fmt.Printf(" %d=%.4f/%.4f", price, b.tps(price, 0), b.tps(price, 5000))
			}
			fmt.Println()
		}
	}
}
