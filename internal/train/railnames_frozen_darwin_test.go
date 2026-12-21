//go:build darwin && cgo && metal

package train

import (
	"fmt"
	"os"
	"slices"
	"testing"
)

// In this study all trainable matrices belong to pass 2. Identical input
// token sequences therefore have identical pass-1 activations for the
// lifetime of a run. This cache exists only on the training Mac.
type namesFrozen struct {
	gpu            *metalDevice
	prefix, length []int
	hidden, cut    int
	rows           []int
	cache          map[string][]float32
	hits           int
}

func (f *namesFrozen) init(m *model, c pixelCodec, batch [][]symbol, ctx []int) {
	if m.query != queryValue || c.Loop != "W2" || c.Mode != "A" || (len(batch) != 16 && len(batch) != 4) {
		panic("unexpected frozen plan")
	}
	n := 0
	f.prefix = slices.Clone(ctx)
	for _, s := range batch {
		n = max(n, len(s)-1)
		f.length = append(f.length, len(s))
	}
	g := &graph{shape: m.shape, rows: len(batch) * n, length: n, pixelMode: c.Mode, loop: c.Loop, query: m.query, weights: map[string]tensor{}}
	for _, k := range m.names {
		g.weights[k] = g.new(len(m.w[k].x))
	}
	g.ids = g.space(g.rows)
	g.labels = g.space(g.rows)
	g.losses = g.space(g.rows)
	g.hits = g.space(g.rows)
	g.angles = g.space(n * g.h)
	x := g.byteLookup(g.ids, g.weights["embed.weight"])
	x = g.cyclic(x, trimmedSweep)
	f.hidden, f.cut = x.x, len(g.forward)
	g.reverse = nil // No trainable path upstream of this point.
	g.pass = 1
	h := g.cyclic(x, trimmedSweep)
	h = g.norm(h, g.weights["final.weight"])

	// Gather only the hidden states which predict answer characters or
	// their delimiter. Restore the gradient to its original position.
	for i, s := range batch {
		for j := ctx[i] - 1; j < len(s)-1; j++ {
			f.rows = append(f.rows, i*n+j)
		}
	}
	dense := g.rows
	g.rows = len(f.rows)
	a := g.new(g.rows * g.d)
	pos := 0
	for i, s := range batch {
		count := (len(s) - ctx[i]) * g.d
		offset := (i*n + ctx[i] - 1) * g.d
		g.fwd("pack", count, h.x+offset, a.x+pos, g.d, g.d)
		g.back("packG", count, h.g+offset, a.g+pos, g.d, g.d)
		pos += count
	}
	y := g.linear(a, g.weights["embed.weight"])
	g.fwd("lossGrad", g.rows, g.labels, y.x, y.g, g.losses, g.hits, m.v)
	g.inferenceEnd = len(g.forward)
	g.rows = dense

	// Drop weight-only reductions for fixed matrices. Keep dx and the
	// gradients of both factors of every trainable projection.
	trainable := map[int]bool{}
	for _, pair := range append(slices.Clone(m.queryDelta[:]), m.valueDelta[:]...) {
		for _, k := range m.names {
			if &m.w[k].x[0] == &pair.a.x[0] || &m.w[k].x[0] == &pair.b.x[0] {
				trainable[g.weights[k].g] = true
			}
		}
	}
	if len(trainable) != 14 {
		panic("adapter factors")
	}
	dw, rmsDW := op("dw", 0).name, op("rmsDW", 0).name
	for _, i := range slices.Backward(g.reverse) {
		if i.name == rmsDW || i.name == dw && !trainable[int(i.args[2])] {
			continue
		}
		g.forward = append(g.forward, i)
	}
	g.reverse = nil
	// Reserve an arena with the standard allocator, then install the
	// smaller, constant-shape plan on a dedicated training device.
	mustWiki(f.gpu.prepare(m, len(batch), n, 0, c))
	if g.size > len(f.gpu.mem) {
		panic("frozen plan larger than dense")
	}
	f.gpu.graph = g
	f.gpu.mem = f.gpu.mem[:g.size]
	f.cache = make(map[string][]float32)
}

func (f *namesFrozen) train(m *model, c pixelCodec, input, target [][]symbol, ctx []int) metrics {
	if f.cache == nil {
		f.init(m, c, input, ctx)
	}
	gpu := f.gpu
	if !slices.Equal(ctx, f.prefix) || len(input) != len(ctx) || len(target) != len(ctx) {
		panic("prefix changed")
	}
	mustWiki(gpu.prepare(m, len(input), gpu.length, 0, c))
	a := gpu.mem
	for i := range gpu.rows {
		a[gpu.ids+i] = -1
	}
	keys := make([]string, len(input))
	width := gpu.length * m.d
	hit := true
	k := 0
	for i, seq := range input {
		if len(seq) != f.length[i] || len(seq) != len(target[i]) {
			panic("shape changed")
		}
		key := make([]rune, len(seq)-1)
		for j, z := range seq[:len(seq)-1] {
			key[j] = rune(z[0])
			a[gpu.ids+i*gpu.length+j] = float32(z[0])
			if j+1 >= ctx[i] {
				a[gpu.labels+k] = float32(target[i][j+1][0])
				k++
			}
		}
		keys[i] = string(key)
		if f.cache[keys[i]] == nil {
			hit = false
		}
	}
	if k != len(f.rows) {
		panic("target count")
	}
	all := gpu.forward
	if hit {
		// restoreRows adds into the destination. Leave the entire tensor
		// zero on a partial miss, since the full batch will be recomputed.
		for i, key := range keys {
			copy(a[f.hidden+i*width:], f.cache[key])
		}
		gpu.forward = all[f.cut:]
		f.hits++
	}
	mustWiki(gpu.dispatch(m, true))
	gpu.forward = all
	if !hit {
		for i, key := range keys {
			if f.cache[key] == nil {
				start := f.hidden + i*width
				f.cache[key] = slices.Clone(a[start : start+width])
			}
		}
	}
	var met metrics
	for i := range f.rows {
		met.n++
		met.loss += float64(a[gpu.losses+i])
		met.hits += int(a[gpu.hits+i])
	}
	if !finite(met.loss) {
		panic("nonfinite loss")
	}
	// The trace collector uses the original dense hit offsets.
	for i, row := range slices.Backward(f.rows) {
		a[gpu.hits+row] = a[gpu.hits+i]
	}
	return met
}

func TestRailNamesFrozen(t *testing.T) {
	if os.Getenv("RN_FROZEN") != "1" {
		t.Skip("RN_FROZEN=1")
	}
	t.Chdir("../..")
	base, _ := qOriginal(t)
	a, c, ad := qAdapt(t, "QVWide", 42)
	b, _, bd := qAdapt(t, "QVWide", 42)
	left, right := newOptimizer(ad), newOptimizer(bd)
	regular := loopDevice(t)
	compact := &namesFrozen{gpu: loopDevice(t)}
	stream := namesPairs().schedule(42)
	for i, idx := range []int{0, 1, 0, 0, 1, 0, 1, 0} {
		batch, ctx, n := namesBatch(c, stream[idx][:])
		input := batch
		if i == 3 || i == 5 {
			input = namesHistory(c, batch, ctx, [4]bool{false, true, true, false})
		}
		x, e := regular.pixelTargets(a, c, input, batch, ctx, true)
		mustWiki(e)
		y := compact.train(b, c, input, batch, ctx)
		loss, grad, weight := compareMetal(t, ad, bd, x, y)
		var sx, sy namesTotals
		sx.add(regular, batch, ctx, x)
		sy.add(compact.gpu, batch, ctx, y)
		if loss != 0 || grad != 0 || weight != 0 || sx != sy || n != y.n {
			t.Fatal(i, loss, grad, weight, sx, sy)
		}
		mustWiki(left.update(n, i, .001, true))
		mustWiki(right.update(n, i, .001, true))
		fmt.Println(i, n, "cache hits", compact.hits, "loss/gradient/weight differences", loss, grad, weight)
	}
	if compact.hits != 5 {
		t.Fatal("wrong reuse", compact.hits)
	}
	namesCheckModel(t, base, b, c)
}
