//go:build darwin && cgo && metal

package train

import (
	"fmt"
	"slices"
)

func (g *graph) byteLookup(ids int, w tensor) tensor {
	x := g.new(g.rows * g.d)
	g.fwd("byteLookup", x.n, ids, w.x, x.x, g.d)
	g.back("lookupG", w.n, ids, x.g, w.g, g.d, g.rows)
	return x
}

func pixelPlan(m *model, batch, n int, c pixelCodec) *graph {
	g := &graph{shape: m.shape, rows: batch * n, length: n, pixelMode: c.Mode, loop: c.Loop, query: m.query, weights: map[string]tensor{}}
	for _, k := range m.names {
		g.weights[k] = g.new(len(m.w[k].x))
	}
	size := len(c.widths) * g.rows
	g.ids = g.space(size)
	g.labels = g.space(size)
	g.losses = g.space(size)
	g.hits = g.space(size)
	g.angles = g.space(n * g.h)
	var x tensor
	switch c.Mode {
	case "C":
		rgb := tensor{g.ids, g.space(size), size}
		x = g.add(g.linear(rgb, g.weights["rgb.weight"]), g.weights["rgb.bias"])
	case "D":
		x = g.byteLookup(g.ids, g.weights["input.0"])
		for j := 1; j < 4; j++ {
			x = g.add(x, g.byteLookup(g.ids+j*g.rows, g.weights[channelName("input", j)]))
		}
	default:
		x = g.byteLookup(g.ids, g.weights["embed.weight"])
	}
	// Never detach x between passes. All adjoints accumulate into the
	// same parameter tensors, with exactly one embedding and final norm.
	for pass := range c.Loop.passes() {
		g.pass = pass
		x = g.cyclic(x, trimmedSweep)
	}
	h := g.norm(x, g.weights["final.weight"])
	for j, width := range c.widths {
		offset := j * g.rows
		var y tensor
		if len(c.widths) == 1 {
			y = g.linear(h, g.weights["embed.weight"])
		} else {
			if j > 0 {
				h = g.add(h, g.byteLookup(g.labels+offset-g.rows, g.weights[channelName("cond", j-1)]))
			}
			y = g.add(g.linear(h, g.weights[channelName("head", j)]), g.weights[channelName("bias", j)])
			if c.Mode == "D" && j == 1 {
				g.fwd("utfMask", y.n, g.labels, y.x)
			}
		}
		g.fwd("lossGrad", g.rows, g.labels+offset, y.x, y.g, g.losses+offset, g.hits+offset, width)
	}
	g.inferenceEnd = len(g.forward)
	slices.Reverse(g.reverse)
	g.forward = append(g.forward, g.reverse...)
	g.reverse = nil
	return g
}

func (gpu *metalDevice) pixelBatch(m *model, c pixelCodec, batch [][]symbol, train bool) (metrics, error) {
	return gpu.pixelContext(m, c, batch, nil, train)
}

// context counts unscored prefix symbols, including the first input.
func (gpu *metalDevice) pixelContext(m *model, c pixelCodec, batch [][]symbol, context []int, train bool) (metrics, error) {
	return gpu.pixelTargets(m, c, batch, batch, context, train)
}

// The model can receive a corrupted history with the original labels.
// Both sequences include a final label and must have identical alignment.
func (gpu *metalDevice) pixelTargets(m *model, c pixelCodec, batch, targets [][]symbol, context []int, train bool) (metrics, error) {
	var r metrics
	if len(batch) != len(targets) || (context != nil && len(context) != len(batch)) {
		return r, fmt.Errorf("pixel target batch size mismatch")
	}
	n := 0
	for i, seq := range batch {
		if len(seq) == 0 || len(targets[i]) != len(seq) {
			return r, fmt.Errorf("misaligned pixel targets at sequence %d", i)
		}
		n = max(n, len(seq)-1)
	}
	if n < 1 {
		return r, fmt.Errorf("empty pixel batch")
	}
	if err := gpu.prepare(m, len(batch), n, 0, c); err != nil {
		return r, err
	}
	a := gpu.mem
	size := len(c.widths) * gpu.rows
	for i := range size {
		a[gpu.labels+i] = -1
		a[gpu.ids+i] = -1
	}
	for i, seq := range batch {
		for j, z := range seq[:len(seq)-1] {
			row := i*n + j
			for k := range c.widths {
				off := k*gpu.rows + row
				if c.Mode == "C" {
					a[gpu.ids+3*row+k] = float32(max(0, z[k]))/127.5 - 1
				} else {
					a[gpu.ids+off] = float32(z[k])
				}
				if context == nil || j+1 >= context[i] {
					a[gpu.labels+off] = float32(targets[i][j+1][k])
				}
			}
		}
	}
	if err := gpu.dispatch(m, train); err != nil {
		return r, err
	}
	for i := range size {
		if a[gpu.labels+i] >= 0 {
			r.loss += float64(a[gpu.losses+i])
			r.n++
			r.hits += int(a[gpu.hits+i])
		}
	}
	if !finite(r.loss) || r.n == 0 {
		return r, fmt.Errorf("invalid pixel loss %v", r.loss)
	}
	return r, nil
}
