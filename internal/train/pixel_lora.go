package train

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
)

// The five Q projections share their original weights between passes.
// Only the application of the low-rank residual depends on the pass.
type queryLoRA string

const (
	querySecond    queryLoRA = "second"
	queryBoth      queryLoRA = "both"
	queryValue     queryLoRA = "second-qv"
	queryValueBoth queryLoRA = "both-qv"
	queryRank                = 3
)

func (q queryLoRA) valid() bool     { return q == querySecond || q == queryBoth || q.withValue() }
func (q queryLoRA) withValue() bool { return q == queryValue || q == queryValueBoth }
func (q queryLoRA) active(pass int) bool {
	return q == queryBoth || q == queryValueBoth || (q == querySecond || q == queryValue) && pass == 1
}

type queryFactors struct{ a, b vec }

// A is Gaussian and B starts at zero. Alpha/rank is one. The optimizer
// only sees the new tensors, including for weight decay.
func (m *model) attachQuery(mode queryLoRA, seed int) *model {
	if !mode.valid() || m.query != "" || m.kind != "wm" || m.depth != 5 {
		panic("invalid query adapter")
	}
	m.query = mode
	delta := &model{w: map[string]vec{}, shapes: map[string][]int{}}
	rng := rand.New(rand.NewPCG(uint64(seed), 20261221))
	factors := func(prefix string, rank, width int) queryFactors {
		add := func(tag string, out, in int) vec {
			key := prefix + tag + ".weight"
			v := alloc(out * in)
			for _, dst := range []*model{m, delta} {
				dst.names = append(dst.names, key)
				dst.w[key] = v
				dst.shapes[key] = []int{out, in}
			}
			return v
		}
		p := queryFactors{add("a", rank, m.d), add("b", width, rank)}
		for j := range p.a.x {
			p.a.x[j] = float32(rng.NormFloat64() / math.Sqrt(float64(m.d)))
		}
		return p
	}
	for i := range m.blocks {
		rank := queryRank
		if mode.withValue() {
			rank = 1
			if i == m.depth-1 {
				rank = 2
			}
		}
		m.queryDelta[i] = factors(fmt.Sprintf("layers.%d.q", i), rank, m.d)
	}
	if mode.withValue() {
		for i := range m.valueDelta {
			m.valueDelta[i] = factors(fmt.Sprintf("vmix.proj.%d.", i), 6, m.d/2)
		}
	}
	slices.Sort(m.names)
	return delta
}

func (m *model) projectQuery(t *tape, h vec, layer, pass int) vec {
	b := m.blocks[layer]
	y := t.norm(b.att, h)
	q := t.linear(b.q, y)
	if m.query.active(pass) {
		p := m.queryDelta[layer]
		q = t.add(q, t.linear(p.b, t.linear(p.a, y)))
	}
	return q
}
