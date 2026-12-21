//go:build darwin && cgo && metal

package train

import (
	"fmt"
	"slices"
)

// A tensor is a pair of offsets (value and adjoint) into one shared
// float32 arena. Rows are batch-major, then time, then feature.
type tensor struct{ x, g, n int }
type sweepMode int

const (
	fullSweep sweepMode = iota
	compactSweep
	trimmedSweep
)

type graph struct {
	pixelMode    string
	loop         pixelLoop
	query        queryLoRA
	pass         int
	inferenceEnd int
	// length always describes the full KV cache. rows counts active queries.
	// lane is 0 for dense, 1 for even and 2 for odd positions.
	lane int
	shape
	rows, length, warm, size          int
	ids, labels, losses, hits, angles int
	weights                           map[string]tensor
	forward, reverse                  []instruction
}

func (g *graph) space(n int) int { start := g.size; g.size += n; return start }

func (g *graph) new(n int) tensor { return tensor{g.space(n), g.space(n), n} }

func (g *graph) fwd(name string, n int, args ...int) {
	g.forward = append(g.forward, op(name, n, args...))
}

func (g *graph) back(name string, n int, args ...int) {
	g.reverse = append(g.reverse, op(name, n, args...))
}

func (g *graph) linear(x, w tensor) tensor {
	d := x.n / g.rows
	k := w.n / d
	y := g.new(g.rows * k)
	g.fwd("linear", y.n, x.x, w.x, y.x, d, k)
	g.back("dx", x.n, y.g, w.x, x.g, d, k)
	g.back("dw", w.n, y.g, x.x, w.g, d, k, g.rows)
	return y
}

func (g *graph) norm(x, w tensor) tensor {
	y := g.new(x.n)
	n := x.n / w.n
	scale := g.space(n)
	g.fwd("rms", n, x.x, w.x, y.x, scale, w.n)
	g.back("rmsDX", n, x.x, w.x, y.x, scale, y.g, x.g, w.n)
	g.back("rmsDW", w.n, x.x, y.g, scale, w.g, w.n, x.n)
	return y
}

func (g *graph) add(x, b tensor) tensor {
	y := g.new(x.n)
	g.fwd("plusF", x.n, x.x, b.x, y.x, b.n)
	for _, v := range []tensor{x, b} {
		g.back("reduceG", v.n, y.g, v.g, v.n, y.n)
	}
	return y
}

func (g *graph) gate(x, u tensor) tensor {
	y := g.new(x.n)
	g.fwd("swiglu", x.n, x.x, u.x, y.x)
	g.back("swigluG", x.n, x.x, u.x, y.g, x.g, u.g)
	return y
}

func (g *graph) rotate(x tensor) tensor {
	y := g.new(x.n)
	d := x.n / g.rows
	g.fwd("rope", x.n/2, x.x, y.x, g.angles, d, g.length, g.h, 0, g.lane)
	g.back("rope", x.n/2, y.g, x.g, g.angles, d, g.length, g.h, 1, g.lane)
	return y
}

func (g *graph) attention(q, k, v tensor) tensor {
	d, h, n := g.d, g.h, g.length
	heads := q.n / h
	p := g.new(heads * n)
	y := g.new(q.n)
	g.fwd("scores", heads, q.x, k.x, p.x, d, h, n, g.lane)
	g.fwd("contextF", y.n, p.x, v.x, y.x, d, h, n, g.lane)
	g.back("kvG", k.n, p.g, q.x, p.x, y.g, k.g, v.g, d, h, n, g.lane)
	g.back("contextF", q.n, p.g, k.x, q.g, d, h, n, g.lane)
	g.back("scoresG", heads, y.g, y.x, v.x, p.x, p.g, d, h, n, g.lane)
	return y
}

func (g *graph) pack(xs ...tensor) tensor {
	d := g.d
	y := g.new(g.rows * d * len(xs))
	for j, x := range xs {
		g.fwd("pack", x.n, x.x, y.x+j*d, d, d*len(xs))
		g.back("packG", x.n, x.g, y.g+j*d, d, d*len(xs))
	}
	return y
}

func (g *graph) pool(states [5]tensor) (out [4]tensor) {
	for r, p := range []string{"kmix.", "vmix."} {
		var z [5]tensor
		for j, x := range states {
			z[j] = g.norm(x, g.weights[p+"pre.weight"])
		}
		flat := g.pack(z[0], z[2], z[4])
		a := g.add(g.linear(flat, g.weights[p+"router.weight"]), g.weights[p+"router.bias"])
		all := g.pack(z[:]...)
		for c, s := range []string{"0.weight", "1.weight"} {
			y := g.new(g.d * g.rows)
			g.fwd("mixF", y.n, all.x, a.x+c*5, y.x, g.d)
			g.back("mixGX", all.n, a.x+c*5, y.g, all.g, g.d)
			g.back("mixGW", g.rows*5, all.x, y.g, a.g+c*5, g.d)
			value := g.norm(y, g.weights[p+"post.weight"])
			v := g.linear(value, g.weights[p+"proj."+s])
			if r == 0 {
				v = g.rotate(g.norm(v, g.weights["kn."+s]))
			} else if g.query.withValue() && g.query.active(g.pass) {
				prefix := fmt.Sprintf("vmix.proj.%d.", c)
				v = g.add(v, g.linear(g.linear(value, g.weights[prefix+"a.weight"]), g.weights[prefix+"b.weight"]))
			}
			out[r*2+c] = v
		}
	}
	return
}

func (g *graph) choose(even, odd tensor) tensor {
	y := g.new(even.n)
	g.fwd("parity", y.n, even.x, odd.x, y.x, y.n/g.rows, g.length)
	g.back("parityG", y.n, even.g, odd.g, y.g, y.n/g.rows, g.length)
	return y
}

func (g *graph) shift(x tensor, slot int) tensor {
	y := g.new(x.n)
	d := g.d / 2
	b := g.weights["boundary"]
	g.fwd("shiftF", x.n, x.x, b.x+slot*d, y.x, d, g.length)
	g.back("shiftG", x.n, x.g, y.g, d, g.length)
	g.back("reduceG", d, y.g, b.g+slot*d, d*g.length, y.n)
	return y
}

func (g *graph) layers(x tensor, cache [4]tensor, skipLast bool) (tensor, [5]tensor) {
	var states [5]tensor
	for i := range g.depth {
		states[i] = x
		if skipLast && i == g.depth-1 {
			break
		}
		w := func(name string) tensor { return g.weights[fmt.Sprintf("layers.%d.%s.weight", i, name)] }
		for range g.loop.applications(i) {
			y := g.norm(x, w("att"))
			q := g.linear(y, w("q"))
			if g.query.active(g.pass) {
				q = g.add(q, g.linear(g.linear(y, w("qa")), w("qb")))
			}
			q = g.rotate(q)
			k, v := cache[i%2], cache[2+i%2]
			if g.kind == "tf" {
				k = g.rotate(g.linear(y, w("k")))
				v = g.linear(y, w("v"))
			}
			x = g.add(x, g.linear(g.attention(q, k, v), w("out")))
			y = g.norm(x, w("ff"))
			u := g.gate(g.linear(y, w("gate")), g.linear(y, w("up")))
			x = g.add(x, g.linear(u, w("down")))
		}
	}
	return x, states
}

// Gather each subset once. The matching add back into x.g must survive
// detachment of the warm sweeps along with the embedding lookup.
func (g *graph) subset(x tensor, lane int) tensor {
	n := g.length
	rows := g.rows / n * ((n + 2 - lane) / 2)
	y := g.new(rows * g.d)
	g.fwd("subset", y.n, x.x, y.x, g.d, n, lane)
	g.back("restoreRows", y.n, x.g, y.g, g.d, n, lane)
	return y
}

// Replace one parity in a fresh snapshot so earlier attention calls can
// still read the old cache during backpropagation.
func (g *graph) replace(old, part tensor) tensor {
	y := g.new(old.n)
	g.fwd("replaceRows", y.n, old.x, part.x, y.x, g.d/2, g.length, g.lane)
	g.back("replaceGrad", y.n, old.g, part.g, y.g, g.d/2, g.length, g.lane)
	return y
}

func (g *graph) cyclic(x tensor, mode sweepMode) tensor {
	denseRows := g.rows
	compact := mode != fullSweep && g.length > 1
	inputs := [2]tensor{x, x}
	if compact {
		inputs = [2]tensor{g.subset(x, 1), g.subset(x, 2)}
	}
	keep := len(g.reverse)
	raw := g.pool([5]tensor{x, x, x, x, x})
	var even tensor
	turns := 4 + 2*g.warm
	for turn := range turns {
		// Detach warm sweeps but keep the original embedding lookup.
		// Subsequent shifts still accumulate boundary gradients.
		if g.warm > 0 && turn == 2*g.warm {
			g.reverse = g.reverse[:keep]
		}
		var cache [4]tensor
		for i, v := range raw {
			cache[i] = g.shift(v, i)
		}
		input := inputs[turn%2]
		if compact {
			g.lane = 1 + turn%2
			g.rows = input.n / g.d
		}
		y, states := g.layers(input, cache, mode == trimmedSweep && turn < turns-2)
		if turn == turns-1 {
			if !compact {
				return g.choose(even, y)
			}
			g.lane, g.rows = 0, denseRows
			out := g.new(x.n)
			for i, part := range []tensor{even, y} {
				g.fwd("restoreRows", part.n, out.x, part.x, g.d, g.length, i+1)
				g.back("subset", part.n, out.g, part.g, g.d, g.length, i+1)
			}
			return out
		}
		if turn == turns-2 {
			even = y
		}
		// Commit after all layers have read the previous snapshot.
		for i, v := range g.pool(states) {
			if compact {
				raw[i] = g.replace(raw[i], v)
			} else if turn%2 == 0 {
				raw[i] = g.choose(v, raw[i])
			} else {
				raw[i] = g.choose(raw[i], v)
			}
		}
	}
	panic("missing final sweep")
}

func plan(m *model, batch, n, warm int, mode sweepMode) *graph {
	g := &graph{shape: m.shape, rows: batch * n, length: n, warm: warm, weights: map[string]tensor{}}
	for _, k := range m.names {
		g.weights[k] = g.new(len(m.w[k].x))
	}
	g.ids = g.space(g.rows)
	g.labels = g.space(g.rows)
	g.losses = g.space(g.rows)
	g.hits = g.space(g.rows)
	g.angles = g.space(n * g.h)
	emb := g.weights["embed.weight"]
	x := g.new(g.rows * g.d)
	g.fwd("lookup", x.n, g.ids, emb.x, x.x, g.d)
	g.back("lookupG", emb.n, g.ids, x.g, emb.g, g.d, g.rows)
	if g.kind == "wm" {
		x = g.cyclic(x, mode)
	} else {
		x, _ = g.layers(x, [4]tensor{}, false)
	}
	logits := g.linear(g.norm(x, g.weights["final.weight"]), emb)
	g.fwd("lossGrad", g.rows, g.labels, logits.x, logits.g, g.losses, g.hits, g.v)
	slices.Reverse(g.reverse)
	g.forward = append(g.forward, g.reverse...)
	g.reverse = nil
	return g
}
