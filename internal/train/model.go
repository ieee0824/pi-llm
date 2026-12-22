package train

import (
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/ieee0824/pi-llm/internal/prepare"
)

type shape struct {
	d, f, v, h, depth int
	kind              string
	shift             int
}

type model struct {
	shape
	shapes     map[string][]int
	names      []string
	w          map[string]vec
	emb, final vec
	blocks     []block
	query      queryLoRA
	queryDelta [5]queryFactors
	valueDelta [2]queryFactors
}

type block struct{ att, q, k, v, out, ff, gate, up, down vec }

func (s shape) fields() map[string][]int {
	if s.kind != "phrase" {
		return prepare.ModelShapes(s.d, s.f, s.v, s.h, s.kind == "tf")
	}
	m := map[string][]int{"emb.weight": {s.v, s.d}, "norm.weight": {s.d}, "pos": {52, s.d}}
	for i := range s.depth {
		for k, v := range map[string][]int{"att": {s.d}, "ff": {s.d}, "qkv": {3 * s.d, s.d}, "proj": {s.d, s.d}, "up": {s.f, s.d}, "down": {s.d, s.f}} {
			m[fmt.Sprintf("layers.%d.%s.weight", i, k)] = v
		}
	}
	return m
}

func newModel(s shape, seed int) *model {
	m := &model{shape: s, shapes: s.fields(), w: map[string]vec{}}
	m.names = slices.Sorted(maps.Keys(m.shapes))
	rng := rand.New(rand.NewPCG(uint64(seed), 17))
	for _, k := range m.names {
		dims := m.shapes[k]
		n := 1
		for _, d := range dims {
			n *= d
		}
		a := alloc(n)
		m.w[k] = a
		for i := range a.x {
			switch {
			case strings.HasSuffix(k, "router.bias"):
				if i == 0 || i == 6 {
					a.x[i] = 1
				}
			case len(dims) == 1:
				a.x[i] = 1
			case k == "embed.weight" || k == "emb.weight":
				a.x[i] = float32(rng.NormFloat64() / math.Sqrt(float64(s.d)))
			case k == "pos":
				a.x[i] = float32(.22 * rng.NormFloat64())
			case k == "boundary":
				a.x[i] = float32(.1 * rng.NormFloat64())
			default:
				a.x[i] = float32((2*rng.Float64() - 1) / math.Sqrt(float64(dims[1])))
				if strings.HasSuffix(k, "router.weight") {
					a.x[i] *= .02
				}
			}
		}
	}
	m.emb, m.final = m.w["embed.weight"], m.w["final.weight"]
	if s.kind == "phrase" {
		m.emb, m.final = m.w["emb.weight"], m.w["norm.weight"]
	}
	for i := range s.depth {
		get := func(k string) vec { return m.w[fmt.Sprintf("layers.%d.%s.weight", i, k)] }
		l := block{get("att"), get("q"), get("k"), get("v"), get("out"), get("ff"), get("gate"), get("up"), get("down")}
		if s.kind == "phrase" {
			l.q, l.out = get("qkv"), get("proj")
		}
		m.blocks = append(m.blocks, l)
	}
	return m
}

func (m *model) load(path string) error {
	w, e := prepare.LoadFP32(path, m.shapes)
	if e != nil {
		return e
	}
	for k, a := range w {
		copy(m.w[k].x, a)
	}
	return nil
}

func (m *model) count() int {
	n := 0
	for _, a := range m.w {
		n += len(a.x)
	}
	return n
}

func (m *model) clear() {
	for _, a := range m.w {
		clear(a.g)
	}
}

func (m *model) layer(t *tape, b block, x, q vec, past []kv) vec {
	z := t.attention(q, past, m.h, m.shift)
	x = t.add(x, t.linear(b.out, z))
	y := t.norm(b.ff, x)
	u := t.linear(b.up, y)
	if m.kind == "phrase" {
		u = t.gelu(u)
	} else {
		u = t.swiglu(t.linear(b.gate, y), u)
	}
	return t.add(x, t.linear(b.down, u))
}

func (m *model) standard(t *tape, x []vec) []vec {
	for _, b := range m.blocks {
		cache := make([]kv, 0, len(x))
		for j, a := range x {
			y := t.norm(b.att, a)
			q := t.linear(b.q, y)
			var pair kv
			if m.kind == "phrase" {
				pair = kv{q.part(m.d, m.d), q.part(2*m.d, m.d)}
				q = q.part(0, m.d)
			} else {
				q = t.rotate(q, m.h, j)
				pair = kv{t.rotate(t.linear(b.k, y), m.h, j), t.linear(b.v, y)}
			}
			cache = append(cache, pair)
			x[j] = m.layer(t, b, a, q, cache)
		}
	}
	return x
}

func (t *tape) mix(states [5]vec, weights vec) vec {
	z := alloc(len(states[0].x))
	for i, h := range states {
		axpy(z.x, h.x, weights.x[i])
	}
	t.push(func() {
		for i, h := range states {
			axpy(h.g, z.g, weights.x[i])
			weights.g[i] += dot(h.x, z.g)
		}
	})
	return z
}

func (m *model) pool(t *tape, states [5]vec, pos, pass int) [2]kv {
	var out [2]kv
	for r, p := range []string{"kmix.", "vmix."} {
		var z [5]vec
		for i, x := range states {
			z[i] = t.norm(m.w[p+"pre.weight"], x)
		}
		flat := alloc(3 * m.d)
		for i := range 3 {
			copy(flat.x[i*m.d:], z[2*i].x)
		}
		t.push(func() {
			for i := range 3 {
				axpy(z[2*i].g, flat.g[i*m.d:(i+1)*m.d], 1)
			}
		})
		a := t.add(t.linear(m.w[p+"router.weight"], flat), m.w[p+"router.bias"])
		for c := range 2 {
			v := t.norm(m.w[p+"post.weight"], t.mix(z, a.part(c*5, 5)))
			h := t.linear(m.w[p+[]string{"proj.0.weight", "proj.1.weight"}[c]], v)
			if r == 0 {
				out[c].k = t.rotate(t.norm(m.w[[]string{"kn.0.weight", "kn.1.weight"}[c]], h), m.h, pos)
			} else {
				if m.query.withValue() && m.query.active(pass) {
					pair := m.valueDelta[c]
					h = t.add(h, t.linear(pair.b, t.linear(pair.a, v)))
				}
				out[c].v = h
			}
		}
	}
	return out
}

// A sweep reads a snapshot of the whole cache. Committing each position
// immediately would let later queries see states from the same sweep.
func (m *model) cyclic(t *tape, x []vec, warm int) []vec {
	return m.cyclicPass(t, x, warm, "")
}

func (m *model) cyclicPass(t *tape, x []vec, warm int, loop pixelLoop) []vec {
	return m.runCyclic(t, x, warm, loop, 0)
}

func (m *model) runCyclic(t *tape, x []vec, warm int, loop pixelLoop, pass int) []vec {
	n := len(x)
	half := m.d / 2
	bd := m.w["boundary"]
	var cache [2][]kv
	for c := range 2 {
		cache[c] = make([]kv, n)
		cache[c][0] = kv{bd.part(c*half, half), bd.part((c+2)*half, half)}
	}
	write := func(i int, pair [2]kv) {
		for c := range 2 {
			cache[c][i+1] = pair[c]
		}
	}
	frozen := tape{eval: true}
	initial := t
	if warm > 0 {
		initial = &frozen
	}
	for i, h := range x[:n-1] {
		write(i, m.pool(initial, [5]vec{h, h, h, h, h}, i, pass))
	}
	y := make([]vec, n)
	pending := make([][2]kv, n)
	turns := 4 + 2*warm
	for turn := range turns {
		tr := t
		if turn < 2*warm {
			tr = &frozen
		}
		for i := turn % 2; i < n; i += 2 {
			h := x[i]
			var states [5]vec
			for l, b := range m.blocks {
				states[l] = h
				for range loop.applications(l) {
					q := tr.rotate(m.projectQuery(tr, h, l, pass), m.h, i)
					h = m.layer(tr, b, h, q, cache[l%2][:i+1])
				}
			}
			if turn < turns-1 && i < n-1 {
				pending[i] = m.pool(tr, states, i, pass)
			}
			if turn >= turns-2 {
				y[i] = h
			}
		}
		if turn < turns-1 {
			// Attention backward must see exactly the KV views read in this sweep.
			for c := range cache {
				cache[c] = slices.Clone(cache[c])
			}
			for i := turn % 2; i < n-1; i += 2 {
				write(i, pending[i])
			}
		}
	}
	return y
}

type example struct {
	ids     []int
	targets []int
}

type metrics struct {
	loss    float64
	hits, n int
}

func (m *model) forward(t *tape, ids []int, warm int) []vec {
	return m.inputs(t, ids, warm, [2]vec{}, false)
}

func (m *model) inputs(t *tape, ids []int, warm int, pair [2]vec, replace bool) []vec {
	x := make([]vec, len(ids))
	for i, id := range ids {
		x[i] = m.emb.part(id*m.d, m.d)
		if pair[0].x != nil && id < 12 {
			alias := pair[0]
			if id != ids[0] {
				alias = pair[1]
			}
			if replace {
				x[i] = alias
			} else {
				x[i] = t.add(x[i], alias)
			}
		}
		if m.kind == "phrase" {
			x[i] = t.add(x[i], m.w["pos"].part(i*m.d, m.d))
		}
	}
	if m.kind == "wm" {
		return m.cyclic(t, x, warm)
	}
	return m.standard(t, x)
}

func (m *model) sample(a example, warm int, train bool, res *metrics) {
	m.supervise(a, warm, train, res, config{}, 0, 0)
}

func (m *model) supervise(a example, warm int, train bool, res *metrics, c config, step, index int) {
	if len(a.targets) == 0 {
		return
	}
	t := tape{eval: !train}
	h := m.inputs(&t, a.ids[:len(a.ids)-1], warm, c.aliases(step, index), c.substitute())
	if c.Task == "person_aux" {
		z := t.linear(m.emb, t.norm(m.final, h[28]))
		loss, _ := crossEntropy(z, a.ids[42])
		res.loss += loss
	}
	for _, j := range a.targets {
		z := t.linear(m.emb, t.norm(m.final, h[j-1]))
		loss, ok := crossEntropy(z, a.ids[j])
		if c.drills() {
			// Equal weight for the three tasks despite masked drill labels.
			factor := float64(3*c.Batch-2*(c.Batch/4)) / float64(3*c.Batch)
			if j > 12 {
				factor *= float64(c.Batch) / float64(c.Batch-c.Batch/4)
			}
			loss *= factor
			for k := range z.g {
				z.g[k] *= float32(factor)
			}
		}
		res.loss += loss
		res.n++
		if ok {
			res.hits++
		}
	}
	if train {
		t.back()
	}
}
