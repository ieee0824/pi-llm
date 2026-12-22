package train

import "math"

// discountByDistance treats the second occurrence of a short phrase
// specially. If allowFar is true, it spares only repeats whose endpoints
// are more than 16 characters apart. false is the control with the split
// reversed. The history contains generated characters, never the prompt.
func (h *outputHistory) discountByDistance(p []float64, allowFar bool) {
	if h.n < 4 {
		return
	}
	type match struct{ longest, occurrences, lag int }
	v := h.ids[:h.n]
	seen := make(map[int]match)
	for i := 3; i < len(v); i++ {
		if v[i-1] != v[h.n-1] || v[i-2] != v[h.n-2] || v[i-3] != v[h.n-3] {
			continue
		}
		k := 3
		for k < 6 && k < i && v[i-1-k] == v[h.n-1-k] {
			k++
		}
		id := v[i]
		m := seen[id]
		m.longest = max(m.longest, k)
		m.occurrences++
		m.lag = h.n - i
		seen[id] = m
	}
	changed := false
	for id, m := range seen {
		if m.occurrences == 1 && m.longest < 6 && (m.lag > 16) == allowFar {
			continue
		}
		p[id] = math.Ldexp(p[id], -(1 << (m.longest - 3)))
		changed = true
	}
	if changed {
		var sum float64
		for _, q := range p {
			sum += q
		}
		for i := range p {
			p[i] /= sum
		}
	}
}
