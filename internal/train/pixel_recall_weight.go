package train

import (
	"math"
	"slices"
)

// Each mixture is a distribution over output characters. No target,
// input source, or future state is used to choose a weight.
type recallFeatures [6]float64
type recallWeights [7]float64

func (w recallWeights) amount(x recallFeatures) float64 {
	z := w[0]
	for j, a := range x {
		z += w[j+1] * a
	}
	return .5 / (1 + math.Exp(-z))
}

type recallPair struct {
	p, q []float64
	x    recallFeatures
}

func newRecallPair(logits, state []float32, mem []recallEntry) (recallPair, error) {
	p, err := recallDistribution(logits, state, nil, 0, 0)
	if err != nil {
		return recallPair{}, err
	}
	// With no character-valued memory slots the blend is an identity.
	if len(mem) == 0 {
		return recallPair{p: p, q: p}, nil
	}
	q, err := recallDistribution(logits, state, mem, 1, 12)
	if err != nil {
		return recallPair{}, err
	}
	key := recallUnit(state)
	closest := math.Inf(-1)
	for _, slot := range mem {
		var dot float64
		for j, k := range key {
			dot += float64(k) * float64(slot.key[j])
		}
		closest = max(closest, dot)
	}
	var entropy, mass, overlap float64
	for i, a := range p {
		if a > 0 {
			entropy -= a * math.Log(a)
		}
		if q[i] > 0 {
			mass += a
		}
		overlap += min(a, q[i])
	}
	return recallPair{p, q, recallFeatures{entropy, slices.Max(p), mass, closest, slices.Max(q), overlap}}, nil
}

func (a recallPair) probability(i int, w float64) float64 {
	return (1-w)*a.p[i] + w*a.q[i]
}
func (a recallPair) best(w float64) int {
	best, v := 0, a.probability(0, w)
	for i := 1; i < len(a.p); i++ {
		if x := a.probability(i, w); x > v {
			v, best = x, i
		}
	}
	return best
}
