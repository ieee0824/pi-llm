//go:build qwenstudy

// A separately trained second-position proposal head. This binary is
// evaluated on the Mac only. No changes to either frozen network.
package main

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
)

const (
	firstH  = 512
	hintIn  = firstH + d
	hintH   = 128
	hintOut = "build/qwen-15tps/hint.q4"
)

type followNet struct{ w, h []float32 }

func makeHeadInputs(net draftModel, blob []byte, s sample, first []int) []float32 {
	n := len(first)
	if n == 0 {
		return nil
	}
	if n > s.Tail-1 || len(net.W) != firstH*inD {
		panic("invalid hidden shape")
	}
	var data draftData
	data.add(blob, []sample{s})
	hidden := make([]float32, n*firstH)
	product(data.x, net.W, hidden, n, firstH, inD)
	all := make([]float32, n*hintIn)
	for j, id := range first {
		row := all[j*hintIn:][:hintIn]
		for k, v := range hidden[j*firstH:][:firstH] {
			row[k] = max(0, v)
		}
		unit(row[:firstH])
		if id >= 0 {
			embWord(blob, id, row[firstH:])
			unit(row[firstH:])
		}
	}
	return all
}

func (net followNet) forward(input, h, y []float32, n int) {
	product(input, net.w, h, n, hintH, hintIn)
	for i, v := range h[:n*hintH] {
		h[i] = max(v, 0)
	}
	product(h, net.h, y, n, outD, hintH)
}
func trainFollow() {
	first, blob := proposalEval("broad6-top2-more-8-512")
	labels := make(map[int]int)
	for i, id := range first.Out[:outD-1] {
		labels[id] = i
	}
	var x [][]float32
	var t []int
	var prompts int
	for _, g := range []struct {
		n     int
		shard func(int) string
	}{{12, shard}, {8, extendedShard}, {6, broadShard}} {
		for j := range g.n {
			var answers []sample
			load(g.shard(j), &answers)
			for _, r := range answers {
				prompts++
				if r.Tail < 3 {
					continue
				}
				// Teacher forcing is restricted to training. The state is
				// taken at j, and the target at j+2, never used as input.
				ids := r.Top[1 : r.Tail-1]
				a := makeHeadInputs(first, blob, r, ids)
				for k := range ids {
					x = append(x, a[k*hintIn:][:hintIn:hintIn])
					i, ok := labels[r.Top[k+2]]
					if !ok {
						i = outD - 1
					}
					t = append(t, i)
				}
			}
		}
	}
	if len(t) == 0 || len(t) != len(x) {
		panic("data length")
	}
	gen := rand.New(rand.NewPCG(15, 512))
	order := make([]int, len(t))
	for i := range order {
		order[i] = i
	}
	f := followNet{initMat(gen, hintIn, hintH), initMat(gen, hintH, outD)}
	fmt.Printf("train_answers=%d positions=%d dims=%d/%d/%d params=%d rng=15/512\n", prompts, len(t), hintIn, hintH, outD, len(f.w)+len(f.h))
	var aw, ah adamState
	buf := make([]float32, mb*hintIn)
	xt := make([]float32, len(buf))
	h := make([]float32, mb*hintH)
	ht := make([]float32, len(h))
	y := make([]float32, mb*outD)
	yt := make([]float32, len(y))
	dy := make([]float32, len(h))
	bt := make([]float32, len(f.h))
	gw := make([]float32, len(f.w))
	gh := make([]float32, len(f.h))
	const epochs = 8
	for epoch := range epochs {
		gen.Shuffle(len(t), func(i, j int) { order[i], order[j] = order[j], order[i] })
		lr := float32(.0015 * (.6 + .4*math.Cos(math.Pi*float64(epoch)/epochs)))
		var nll float64
		var hit, useful int
		for batch := range slices.Chunk(order, mb) {
			n := len(batch)
			for j, i := range batch {
				copy(buf[j*hintIn:], x[i])
			}
			f.forward(buf, h, y, n)
			for j, i := range batch {
				p := y[j*outD:][:outD]
				if soft(p) == t[i] {
					hit++
					if t[i] != outD-1 {
						useful++
					}
				}
				nll -= math.Log(float64(max(p[t[i]], 1e-30)))
				p[t[i]]--
				for k := range p {
					p[k] /= float32(n)
				}
			}
			transData(f.h, bt, outD, hintH)
			product(y, bt, dy, n, hintH, outD)
			for j, r := range h[:n*hintH] {
				if r <= 0 {
					dy[j] = 0
				}
			}
			transData(y, yt, n, outD)
			transData(h, ht, n, hintH)
			product(yt, ht, gh, outD, hintH, n)
			transData(buf, xt, n, hintIn)
			transData(dy, ht, n, hintH)
			product(ht, xt, gw, hintH, hintIn, n)
			aw.step(f.w, gw, lr)
			ah.step(f.h, gh, lr)
		}
		fmt.Printf("epoch=%d loss=%.5f class=%.4f usable=%.4f\n", epoch+1, nll/float64(len(t)), float64(hit)/float64(len(t)), float64(useful)/float64(len(t)))
	}
	packed := append(wireMatrix(f.w, hintIn), wireMatrix(f.h, hintH)...)
	restored := readHead(packed)
	if !slices.Equal(f.w, restored.w) || !slices.Equal(f.h, restored.h) {
		panic("round-trip")
	}
	check(os.WriteFile(hintOut, packed, 0644))
	fmt.Printf("Q4 bytes=%d sha256=%x\n", len(packed), sha256.Sum256(packed))
}

func readHead(b []byte) followNet {
	if len(b) != (hintIn+outD)*hintH*5/8 {
		panic("invalid auxiliary head")
	}
	expand := func(m, k int) []float32 {
		w := make([]float32, m*k)
		for i := range m {
			for j := range k / 32 {
				p := (i/64*(k/32)+j)*1280 + i%64*4
				scale := math.Float32frombits(binary.LittleEndian.Uint32(b[p+1024:]))
				if math.IsNaN(float64(scale)) || math.IsInf(float64(scale), 0) {
					panic("invalid scale")
				}
				for a := range 32 {
					code := b[p+a/8*256+a%4] >> (a / 4 % 2 * 4) & 15
					w[i*k+j*32+a] = float32(int(code)-8) * scale
				}
			}
		}
		b = b[m*k*5/8:]
		return w
	}
	return followNet{expand(hintH, hintIn), expand(outD, hintH)}
}

type hintChoice struct {
	scores []float32
	ids    map[int]int
	top    int
}

// All provisional tokens come from the current proposal scores. Row j
// does not consume the target at j+1 or the model states produced later.
func (head followNet) hints(net draftModel, blob []byte, s sample, wire []byte, seq []routeEvent, idx map[int]int) []hintChoice {
	n := len(seq)
	h := make([]hintChoice, n)
	if head.w == nil || n == 0 {
		return h
	}
	first := make([]int, n)
	for j, e := range seq {
		first[j], _ = chooseFirst(e.proposals, wire)
	}
	x := makeHeadInputs(net, blob, s, first)
	y := make([]float32, n*outD)
	head.forward(x, make([]float32, n*hintH), y, n)
	for j, id := range first {
		if id < 0 {
			continue
		}
		p := y[j*outD:][:outD:outD]
		soft(p)
		best := 0
		for a, v := range p[:outD-1] {
			if v > p[best] {
				best = a
			}
		}
		h[j] = hintChoice{p, idx, net.Out[best]}
	}
	return h
}

func hintInvariance(head followNet, net draftModel, blob []byte, wire []byte, idx map[int]int, s sample) {
	// Corrupt every suffix ID, runner and hidden value. No decision on
	// the intact prefix is allowed to change (the same batch dimensions).
	seq := routeRows(&net, nil, blob, s, 3)
	n := len(seq)
	original := head.hints(net, blob, s, wire, seq, idx)
	if n < 5 {
		panic("invariance needs a longer example")
	}
	for _, end := range []int{1, n / 2, n - 2} {
		r := s
		r.Top = slices.Clone(s.Top)
		r.Runner = slices.Clone(s.Runner)
		r.IDs = slices.Clone(s.IDs)
		r.Hidden = slices.Clone(s.Hidden)
		for j := end; j < s.Tail; j++ {
			r.Top[j], r.Runner[j] = 13, 17
			r.IDs[len(r.IDs)-r.Tail+j] = 13
			clear(r.Hidden[j*d:][:d])
		}
		after := routeRows(&net, nil, blob, r, 3)
		mutated := head.hints(net, blob, r, wire, after, idx)
		for i := 0; i < end; i++ {
			a, pa := chooseFirst(seq[i].proposals, wire)
			b, pb := chooseFirst(after[i].proposals, wire)
			if a != b || pa != pb || original[i].top != mutated[i].top || !slices.Equal(original[i].scores, mutated[i].scores) {
				panic("future affected proposals")
			}
		}
	}
}
