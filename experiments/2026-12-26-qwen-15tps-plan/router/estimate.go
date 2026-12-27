//go:build qwenstudy

package main

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// A follower must already be committed. The most recent occurrence wins
// ties, not the first one to reach the winning count.
func extraCandidates(pre, ids []int, probs []float32) []int {
	first, second := 0, 1
	if probs[second] > probs[first] {
		first, second = second, first
	}
	for i := 2; i < 1023; i++ {
		if probs[i] > probs[first] {
			first, second = i, first
		} else if probs[i] > probs[second] {
			second = i
		}
	}
	out := []int{ids[second]}
	for w := min(12, len(pre)-1); w >= 1; w-- {
		type votes struct{ n, at int }
		tally := map[int]votes{}
		for k := w; k < len(pre); k++ {
			if slices.Equal(pre[k-w:k], pre[len(pre)-w:]) {
				id := pre[k]
				tally[id] = votes{tally[id].n + 1, k}
			}
		}
		best, id := votes{}, -1
		for p, v := range tally {
			if v.n > best.n || v.n == best.n && v.at > best.at {
				best, id = v, p
			}
		}
		if id >= 0 && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func repeated(prefix []int, id int) bool {
	n := len(prefix)
	if n < 4 {
		return false
	}
	for j := 3; j < n; j++ {
		if prefix[j] == id && slices.Equal(prefix[j-3:j], prefix[n-3:]) {
			return true
		}
	}
	return false
}

type proposal struct {
	id                int
	logit             float32
	extended, flagged bool
}
type placed struct {
	prefix  []int
	options []proposal
	expect  int
	legal   bool
}
type costs struct{ s, m, p float64 }
type candidateSetting struct {
	name        string
	adjust, cut float64
	extra, skip bool
}
type result struct {
	n, tries, hits, flagged, flaghits int
	ms                                float64
}

func (r *result) add(x result) {
	r.n += x.n
	r.tries += x.tries
	r.hits += x.hits
	r.flagged += x.flagged
	r.flaghits += x.flaghits
	r.ms += x.ms
}
func (r result) show(c, name, label string) {
	fmt.Printf("%s\t%s\t%s\t%d\t%d\t%d\t%d\t%d\t%.4f\t%.5f\n", c, name, label, r.n, r.tries, r.hits, r.flagged, r.flaghits, r.ms, 1000*float64(r.n)/r.ms)
}

func events(s sample, net *draftModel, blob, weights []byte) []placed {
	raw := routeRows(net, nil, blob, s, 3)
	return positions(s, raw, weights)
}
func positions(s sample, raw []routeEvent, weights []byte) []placed {
	rows := make([]placed, len(raw))
	for i, r := range raw {
		out := s.Top[:i+1]
		// The last token after a completed EOS has no draft. Rendering EOS as
		// the first member of a pair also prevents the second result returning.
		rows[i] = placed{prefix: out, expect: r.expected, legal: i+2 < 256}
		for _, x := range r.proposals {
			v := fp(weights)
			for j, a := range x.f {
				v += a * fp(weights[(j+1)*4:])
			}
			extra := x.f[4] == 0 && x.f[7] == 0 && x.f[18] == 0 && x.f[19] == 0
			hit := strings.HasSuffix(s.Kind, "-D") && repeated(out, x.id)
			rows[i].options = append(rows[i].options, proposal{x.id, v, extra, hit})
		}
	}
	return rows
}
func chooseProposal(row placed, opt candidateSetting, c costs) (proposal, bool) {
	if !row.legal {
		return proposal{}, false
	}
	cut := opt.cut
	if cut == 0 {
		cut = max(.01, min(.99, (c.m-c.s)/(c.s+c.m-c.p)))
	}
	lim := float32(math.Log(cut / (1 - cut)))
	var best proposal
	found := false
	for _, p := range row.options {
		if !opt.extra && p.extended {
			continue
		}
		score := p.logit
		if p.flagged {
			score -= float32(opt.adjust)
		}
		if score > lim {
			lim = score
			best = p
			found = true
		}
	}
	return best, found && !(best.flagged && opt.skip)
}
func assess(rows []placed, prices [3]costs, opt candidateSetting) result {
	r := result{n: len(rows)}
	for i := 0; i < len(rows); i++ {
		x := rows[i]
		c := prices[min(i/64, 2)]
		p, tries := chooseProposal(x, opt, c)
		if !tries {
			r.ms += c.s
			continue
		}
		r.tries++
		if p.flagged {
			r.flagged++
		}
		if i+1 < len(rows) && p.id == x.expect {
			r.hits++
			if p.flagged {
				r.flaghits++
			}
			r.ms += c.p
			i++
		} else {
			r.ms += c.m
		}
	}
	return r
}

// Only this non-causal upper bound is allowed to use the answer before
// choosing a launch. The dynamic program never shares a token across pairs.
func ceiling(rows []placed, prices [3]costs, scope string, vocab map[int]bool) result {
	n := len(rows)
	dp := make([]float64, n+1)
	hits := make([]int, n+1)
	for i := n - 1; i >= 0; i-- {
		c := prices[min(i/64, 2)]
		dp[i] = dp[i+1] + c.s
		hits[i] = hits[i+1]
		if i+1 >= n {
			continue
		}
		x := rows[i]
		ok := scope == "perfect" || scope == "vocab" && (vocab[x.expect] || slices.Contains(x.prefix, x.expect))
		for _, p := range x.options {
			if (!p.extended || scope != "original") && p.id == x.expect {
				ok = true
			}
		}
		if ok && c.p+dp[i+2] < dp[i] {
			dp[i] = c.p + dp[i+2]
			hits[i] = 1 + hits[i+2]
		}
	}
	return result{n: n, tries: hits[0], hits: hits[0], ms: dp[0]}
}

func readCosts(path, opt string) [3]costs {
	var prices [3]costs
	for _, line := range strings.Split(string(read(path)), "\n") {
		f := strings.Fields(line)
		if len(f) < 10 || f[0] != opt {
			continue
		}
		i := slices.Index([]string{"1-64", "65-128", "129+"}, f[1])
		if i < 0 {
			continue
		}
		val := func(j int) float64 {
			x, e := strconv.ParseFloat(f[j], 64)
			check(e)
			if !(x > 0) {
				panic("not a price")
			}
			return x
		}
		prices[i] = costs{val(7), val(8), val(9)}
	}
	for _, c := range prices {
		if c.s == 0 {
			panic("missing interval")
		}
	}
	return prices
}
func runFixed(phase, path string) {
	net := unpackDraft()
	v := map[int]bool{}
	for _, id := range net.Out[:1023] {
		v[id] = true
	}
	weights := read(trained + "route.bin")
	blob := read("build/qwen/boot/model.sfm")
	set := retrieveFixed(phase)
	if len(weights) != 22*4 {
		panic("weights")
	}
	options := []candidateSetting{{"current", 0, .5, false, false}, {"skip", 0, .5, false, true}, {"next", 100, .5, false, false}}
	options = append(options, candidateSetting{"price", 0, 0, false, false})
	for _, a := range []float64{0, 2, 4, 100} {
		for _, p := range []float64{.5, .4, .3, .2, 0} {
			options = append(options, candidateSetting{fmt.Sprintf("wide-%.0f-%.1f", a, p), a, p, true, false})
		}
	}
	fmt.Println("opt\tpolicy\tquestion\tsteps\tproposals\thits\tmarked\tmarked_hits\tproxy_ms\tproxy_tok_s")
	for _, opt := range []string{"A", "D"} {
		price := readCosts(path, opt)
		all := map[string]result{}
		for _, s := range set {
			if !strings.HasSuffix(s.Kind, "-"+opt) {
				continue
			}
			rows := events(s, &net, blob, weights)
			saveResult := func(name string, r result) {
				r.show(opt, name, s.Kind)
				x := all[name]
				x.add(r)
				all[name] = x
			}
			for _, cfg := range options {
				saveResult(cfg.name, assess(rows, price, cfg))
			}
			for _, scope := range []string{"original", "extended", "vocab", "perfect"} {
				saveResult("oracle-"+scope, ceiling(rows, price, scope, v))
			}
		}
		var labels []string
		for label := range all {
			labels = append(labels, label)
		}
		slices.Sort(labels)
		for _, label := range labels {
			all[label].show(opt, label, "all")
		}
	}
}
