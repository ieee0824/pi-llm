//go:build qwenstudy

package main

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"slices"
)

type nextChoice struct {
	id int
	f  []float32
}
type routeEvent struct {
	proposals      []nextChoice
	expected, base int
}

func flag01(yes bool) float32 {
	if yes {
		return 1
	}
	return 0
}
func routeCandidates(pre []int, runner, similar int, cosine float32, ids []int, probs []float32, style int, aux *draftModel, extra []float32) routeEvent {
	// probabilities of known tokens plus one catch-all class
	best := 0
	for i, v := range probs[:outD-1] {
		if v > probs[best] {
			best = i
		}
	}
	p, other := probs[best], probs[outD-1]
	last := pre[len(pre)-1]
	length, word := suffixGuess(pre)
	if length == 0 {
		word = -1
	}
	net := ids[best]
	e := routeEvent{base: -1}
	cut := float32(.5)
	if len(pre) >= 112 {
		cut = .75
	}
	if p >= cut && p >= other {
		e.base = net
	} else if length >= 3 {
		e.base = word
	}
	opts := []int{net, word}
	if style&1 != 0 {
		opts = append(opts, runner)
	}
	if style&2 != 0 {
		opts = append(opts, similar)
	}
	var second int
	if aux != nil {
		for j, v := range extra[:outD-1] {
			if v > extra[second] {
				second = j
			}
		}
		opts = append(opts, aux.Out[second])
	}
	for k, id := range opts {
		if id < 0 || slices.Contains(opts[:k], id) {
			continue
		}
		idx := slices.Index(ids[:outD-1], id)
		prob := float32(0)
		if idx >= 0 {
			prob = probs[idx]
		}
		same, follow, seen, lag := 0, 0, 0, len(pre)+1
		for i, v := range pre {
			if v == id {
				seen++
				lag = len(pre) - i
			}
			if i+1 < len(pre) && v == last {
				same++
				if pre[i+1] == id {
					follow++
				}
			}
		}
		match := flag01(id == word)
		f := []float32{prob, prob * prob, p, other, flag01(id == net), flag01(idx < 0), flag01(idx < 0) * other, match, float32(min(6, length)) * match, flag01(length >= 3) * match, flag01(id == last), flag01(seen > 0), flag01(seen > 0 && lag <= 12), float32(min(5, seen)), float32(min(5, same)), float32(follow) / float32(max(same, 1)), float32(min(5, follow)), flag01(len(pre) >= 112)}
		if style&1 != 0 {
			f = append(f, flag01(id == runner))
		}
		if style&2 != 0 {
			a := flag01(id == similar)
			f = append(f, a, a*cosine)
		}
		if aux != nil {
			a := slices.Index(aux.Out[:outD-1], id)
			u := float32(0)
			if a >= 0 {
				u = extra[a]
			}
			f = append(f, u, u*u, extra[second], extra[outD-1], flag01(a < 0), flag01(a == second), flag01(net == aux.Out[second]), u*prob)
		}
		e.proposals = append(e.proposals, nextChoice{id, f})
	}
	return e
}
func recentVector(x []float32) (v [128]float32) {
	var norm float64
	for i := range v {
		v[i] = x[7*i]
		norm += float64(v[i]) * float64(v[i])
	}
	inv := float32(1 / math.Sqrt(norm+1e-12))
	for i := range v {
		v[i] *= inv
	}
	return
}
func routeRows(net, aux *draftModel, blob []byte, s sample, style int) []routeEvent {
	var data draftData
	data.add(blob, []sample{s})
	n := len(data.y)
	if n < 1 {
		return nil
	}
	y := make([]float32, n*outD)
	reluNet(net, data.x, make([]float32, n*(len(net.W)/inD)), y, n)
	var mix []float32
	if aux != nil {
		mix = make([]float32, n*outD)
		reluNet(aux, data.x, make([]float32, n*(len(aux.W)/inD)), mix, n)
	}
	history := make([][128]float32, n)
	rows := make([]routeEvent, n)
	for t := range n {
		pre := s.IDs[:len(s.IDs)-s.Tail+t+1]
		if pre[len(pre)-1] != s.Top[t] {
			panic("route needs a genuinely generated prefix")
		}
		logits := y[t*outD:][:outD]
		soft(logits)
		sim, cos := -1, float32(-2.)
		if style&2 != 0 {
			history[t] = recentVector(s.Hidden[t*d:][:d])
			for j := t - 1; j >= max(0, t-128); j-- {
				if s.Top[j] != s.Top[t] {
					continue
				}
				var dot float32
				for k, v := range history[t] {
					dot += v * history[j][k]
				}
				if dot > cos {
					cos = dot
					sim = s.Top[j+1]
				}
			}
		}
		var extra []float32
		if aux != nil {
			extra = mix[t*outD:][:outD]
			soft(extra)
		}
		rows[t] = routeCandidates(pre, s.Runner[t], sim, cos, net.Out, logits, style, aux, extra)
		rows[t].expected = s.Top[t+1]
	}
	return rows
}
func routeFit(net, aux *draftModel, blob []byte, style int) riskFit {
	var train []screenDatum
	for i := range 4 {
		var set []sample
		load(routeShard(i), &set)
		for _, s := range set {
			for _, e := range routeRows(net, aux, blob, s, style) {
				for _, c := range e.proposals {
					train = append(train, screenDatum{c.f, c.id == e.expected, false})
				}
			}
		}
	}
	use := make([]int, len(train[0].scores))
	for j := range use {
		use[j] = j
	}
	fmt.Printf("style=%d events=%d features=%d\n", style, len(train), len(use))
	return fitRisk(train, use, .3)
}
func routeStudy() {
	dst := "more-8-256"
	if len(os.Args) > 2 {
		dst = os.Args[2]
	}
	net, blob := proposalEval(dst)
	var aux *draftModel
	styles := []int{0, 1, 2, 3}
	if len(os.Args) > 3 {
		var x draftModel
		load(os.Args[3], &x)
		_ = wireMatrix(x.W, inD)
		_ = wireMatrix(x.H, len(x.W)/inD)
		aux = &x
		dst += "-plus-" + os.Args[3]
		styles = []int{3}
	}
	groups := testGroups()
	short := groups[2][0]
	short.IDs = short.IDs[:len(short.IDs)-short.Tail+256]
	short.Tail = 256
	groups = append(groups, []sample{short})
	fmt.Printf("draft=%s training=route0..3. columns=pair prior LRU512 valid broad6 LRU256. ms(hit/test)\n", dst)
	for _, style := range styles {
		f := routeFit(&net, aux, blob, style)
		var wire []byte
		for _, v := range f.W {
			wire = binary.LittleEndian.AppendUint32(wire, math.Float32bits(float32(v)))
		}
		fmt.Printf("coef=%v sha=%x\n", f.W, sha256.Sum256(wire))
		check(os.WriteFile(fmt.Sprintf("%s/route-%s-%d.bin", work, dst, style), wire, 0644))
		scores := make([][10]proposalPlan, len(groups))
		for g, group := range groups {
			for _, s := range group {
				rows := routeRows(&net, aux, blob, s, style)
				for k := range 10 {
					o := &scores[g][k]
					o.m += len(rows)
					for j := 0; j+1 < len(rows); j++ {
						r := rows[j]
						chosen := r.base
						if k > 0 {
							cut := .25 + .05*float64(k)
							score := math.Log(cut / (1 - cut))
							chosen = -1
							for _, opt := range r.proposals {
								v := f.score(opt.f)
								if v > score {
									chosen = opt.id
									score = v
								}
							}
						}
						if chosen < 0 {
							continue
						}
						o.a++
						if chosen == r.expected {
							o.h++
							j++
						}
					}
				}
			}
		}
		for k := range 10 {
			fmt.Printf("mode=%d p=%.2f", style, []float64{0, .30, .35, .40, .45, .50, .55, .60, .65, .70}[k])
			for _, c := range scores {
				o := c[k]
				fmt.Printf(" %.2f(%d/%d)", float64(110*(o.m-o.a-o.h)+150*o.a)/float64(o.m), o.h, o.a)
			}
			fmt.Println()
		}
	}
}
