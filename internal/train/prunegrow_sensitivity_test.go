package train

import (
	"math"
	"slices"
	"testing"
)

// The selector is a first derivative with respect to a shared channel
// multiplier. Check against perturbing the real output column in both passes.
func TestPruneGrowSensitivity(t *testing.T) {
	c := codec("A", "兄と私が海まで歩いた。")
	c.Loop, c.QueryLoRA = "W2", queryValue
	m := c.model(215, 16, 24)
	m.attachQuery(c.QueryLoRA, 6)
	seq := c.encode(c.Alphabet)
	opt := newOptimizer(m)
	r := c.reference(m, seq)
	mustWiki(opt.update(r.n, opt.step, .0001, true))
	m.clear()
	c.reference(m, seq)
	scores := pgNewScores(m.f)
	scores.add(m, 1)
	for i, b := range m.blocks {
		largest := slices.Max(scores[i])
		j := slices.Index(scores[i], largest)
		before := slices.Clone(b.down.x)
		loss := func(scale float32) float64 {
			for k := j; k < len(before); k += m.f {
				b.down.x[k] = before[k] * scale
			}
			m.clear()
			return c.reference(m, seq).loss
		}
		const h = .005
		diff := math.Abs((loss(1+h) - loss(1-h)) / (2 * h))
		copy(b.down.x, before)
		if largest <= 0 || math.Abs(diff-largest) > 0.002+0.01*largest {
			t.Fatal(i, j, diff, largest)
		}
	}
}
