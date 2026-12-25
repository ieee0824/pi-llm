//go:build qwenstudy

package main

import (
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"slices"
)

// ID intervals are counted in 128-row jobs. Always include both EOS IDs.
// A margin guard can only trigger a recovery, never certify exactness.
type headStats struct{ n, first, second, rows, full int }

func (s *headStats) add(a, b, c, e, rows int, full bool) {
	s.n++
	if a == c {
		s.first++
		if b == e {
			s.second++
		}
	}
	s.rows += rows
	if full {
		s.full++
	}
}
func (s headStats) show(label string) {
	fmt.Printf("%s n=%d top1=%d (%.4f%%) top2=%d rows=%.1f share=%.4f%% full=%d\n", label, s.n, s.first, 100*float64(s.first)/float64(s.n), s.second, float64(s.rows)/float64(s.n), 100*float64(s.rows)/float64(q.V*s.n), s.full)
}
func screen(set []sample) {
	m := model()
	type cfg struct {
		base, history int
		guard         float32
	}
	var configs []cfg
	for _, base := range []int{1536, 3840, 7680, 15360, 30720, 61440} {
		configs = append(configs, cfg{base, 0, 0})
		for _, guard := range []float32{0, .5, 1.0, 2.0, 4.0} {
			configs = append(configs, cfg{base, 1, guard})
		}
	}
	var totals [3][]headStats
	for i := range totals {
		totals[i] = make([]headStats, len(configs))
	}
	for _, s := range set {
		which := 2
		if s.Kind == "final-pair" || s.Kind == "final" {
			which = 0
		} else if s.Kind == "final-512" {
			which = 1
		}
		y := make([]float32, s.Tail*q.V)
		product(s.Hidden, m[q.Emb], y, s.Tail, q.V, q.D)
		for j := range s.Tail {
			score := y[j*q.V:][:pieces]
			a, b := top(score)
			if a != s.Top[j] || b != s.Runner[j] {
				panic("score drift")
			}
			history := s.IDs[:len(s.IDs)-s.Tail+j]
			for i, c := range configs {
				if i > 0 && c.base == configs[i-1].base && c.history == configs[i-1].history {
					continue
				}
				var keep [q.V / 128]bool
				keep[151645/128] = true
				if c.history == 1 {
					for _, id := range history {
						keep[id/128] = true
					}
				}
				first, second := top(score[:c.base])
				rows := c.base
				// Ascending order gives the same tie rule as the Pi.
				for h := c.base / 128; h < len(keep); h++ {
					if !keep[h] {
						continue
					}
					rows += 128
					for id := h * 128; id < min(h*128+128, pieces); id++ {
						v := score[id]
						if v > score[first] {
							first, second = id, first
						} else if v > score[second] {
							second = id
						}
					}
				}
				for ii := i; ii < len(configs) && configs[ii].base == c.base && configs[ii].history == c.history; ii++ {
					if score[first]-score[second] < configs[ii].guard {
						totals[which][ii].add(a, b, a, b, q.V, true)
					} else {
						totals[which][ii].add(a, b, first, second, rows, false)
					}
				}
			}
		}
	}
	for k, stats := range totals {
		fmt.Println(slices.Clone([]string{"short", "lru", "windows"})[k])
		for i, c := range configs {
			stats[i].show(fmt.Sprintf("base=%d context=%d gap=%.2f", c.base, c.history, c.guard))
		}
	}
}
