package prepare

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
)

// Contexts are stored newest first. A zero suffix is unambiguous because
// the corpus uses ID zero only for padding.
type history [7]uint16
type counts struct {
	next  map[int]int
	total int
}
type query struct {
	x    []int
	y, z int
}

func (q *query) UnmarshalJSON(raw []byte) error {
	var fields []json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || len(fields) != 3 {
		return fmt.Errorf("bad context record")
	}
	if json.Unmarshal(fields[0], &q.x) != nil || json.Unmarshal(fields[1], &q.y) != nil || json.Unmarshal(fields[2], &q.z) != nil || len(q.x) == 0 || q.y <= 0 || q.y >= 8192 || q.z < 0 || q.z >= 8192 {
		return fmt.Errorf("invalid context or target")
	}
	for _, id := range q.x {
		if id <= 0 || id >= 8192 {
			return fmt.Errorf("invalid ID %d", id)
		}
	}
	q.x = append([]int{1}, q.x...)
	return nil
}

type ngram struct {
	tables     map[history]*counts
	unigram    [8192]int
	total, top int
}

func fitNgram(rows [][]int, groups map[string][]query) (*ngram, error) {
	m := &ngram{tables: map[history]*counts{}}
	// Only allocate histories needed for evaluation. Labels never enter counts.
	for _, set := range groups {
		for _, q := range set {
			var key history
			for i := range min(len(q.x), 7) {
				key[i] = uint16(q.x[len(q.x)-1-i])
				if m.tables[key] == nil {
					m.tables[key] = &counts{next: map[int]int{}}
				}
			}
		}
	}
	var seen []int
	for _, row := range rows {
		if len(row) < 2 || row[0] != 1 {
			return nil, fmt.Errorf("invalid training sequence")
		}
		for i := 1; i < len(row); i++ {
			id := row[i]
			if id == 0 {
				break
			}
			if id < 0 || id >= 8192 {
				return nil, fmt.Errorf("invalid training ID %d", id)
			}
			if m.unigram[id] == 0 {
				seen = append(seen, id)
			}
			m.unigram[id]++
			m.total++
			var key history
			for j := range min(i, 7) {
				key[j] = uint16(row[i-1-j])
				c := m.tables[key]
				if c == nil {
					break
				}
				c.total++
				c.next[id]++
			}
		}
	}
	if m.total == 0 {
		return nil, fmt.Errorf("no training tokens")
	}
	for _, id := range seen {
		if m.unigram[id] > m.unigram[m.top] {
			m.top = id
		}
	}
	return m, nil
}

// Interpolated Witten–Bell with additive unigram smoothing.
func (m *ngram) score(q query, modes map[history]int) [3]any {
	var levels []*counts
	prob := func(id int) float64 {
		p := (float64(m.unigram[id]) + .1) / (float64(m.total) + 819.2)
		for _, c := range levels {
			u := float64(len(c.next))
			p = (float64(c.next[id]) + u*p) / (float64(c.total) + u)
		}
		return p
	}
	var result [3]any
	var key history
	for k := 1; k <= 7; k++ {
		if k <= len(q.x) {
			key[k-1] = uint16(q.x[len(q.x)-k])
			if c := m.tables[key]; c != nil && c.total > 0 {
				levels = append(levels, c)
			}
		}
		idx := slices.Index([]int{1, 3, 7}, k)
		if idx < 0 {
			continue
		}
		if q.z != 0 {
			result[idx] = math.Log(prob(q.y) / prob(q.z))
			continue
		}
		best, ok := modes[key]
		if !ok {
			best = m.top
			peak := prob(best)
			for _, c := range levels {
				for id := range c.next {
					if p := prob(id); p > peak || p == peak && id < best {
						best, peak = id, p
					}
				}
			}
			modes[key] = best
		}
		hit := 0
		if best == q.y {
			hit = 1
		}
		result[idx] = [2]any{-math.Log(prob(q.y)), hit}
	}
	return result
}
func ngrams() error {
	var groups map[string][]query
	var rows [][]int
	for path, dst := range map[string]any{"context/cases": &groups, "hundred/dataset": &rows} {
		b, e := os.ReadFile(root + path + ".json")
		if e != nil {
			return e
		}
		if e = json.Unmarshal(b, dst); e != nil {
			return e
		}
	}
	if len(rows) <= 256 || len(groups) == 0 {
		return fmt.Errorf("missing training or evaluation data")
	}
	m, e := fitNgram(rows[256:], groups)
	if e != nil {
		return e
	}
	results := [3]map[string][]any{{}, {}, {}}
	modes := map[history]int{}
	for name, set := range groups {
		for _, q := range set {
			for i, v := range m.score(q, modes) {
				results[i][name] = append(results[i][name], v)
			}
		}
	}
	for i, n := range []int{2, 4, 8} {
		if e = saveJSON(fmt.Sprintf("context/%dgram", n), results[i]); e != nil {
			return e
		}
	}
	fmt.Printf("%d training targets, %d conditions\n", m.total, len(groups))
	return nil
}
