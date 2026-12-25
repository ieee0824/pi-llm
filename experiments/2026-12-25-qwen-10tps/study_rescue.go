//go:build qwenstudy

package main

import (
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"math"
	"os"
	"slices"
)

type rescueCase struct {
	Group, ID, Alt int
	Passed         bool
	Vector         []float32
}

func rescueCases(emb []float32, ids []int, groups [][]sample) []rescueCase {
	riskMode = true
	guard := frozenGuard()
	var out []rescueCase
	vocab := make([]bool, pieces)
	for _, u := range ids[:6144] {
		vocab[u] = true
	}
	for g, group := range groups {
		rows := guardData(emb, group, ids, 6144)
		i := 0
		var alt, top, passed, full int
		for _, s := range group {
			for j, u := range s.Top {
				row := rows[i]
				i++
				if j == 0 {
					continue
				}
				pass := guard(row.scores)
				if !pass {
					full++
				}
				if row.miss1 {
					if vocab[u] || slices.Contains(s.IDs[:len(s.IDs)-s.Tail+j], u) {
						panic("prefix")
					}
					top++
					if pass {
						passed++
					}
				} else {
					u = -1
				}
				b := s.Runner[j]
				if !vocab[b] && !slices.Contains(s.IDs[:len(s.IDs)-s.Tail+j], b) {
					alt++
				} else {
					b = -1
				}
				if u >= 0 || b >= 0 {
					out = append(out, rescueCase{g, u, b, pass, s.Hidden[j*d:][:d]})
				}
			}
		}
		fmt.Printf("group=%d prefix=%d full=%d missed=%d passed_miss=%d runner_out=%d\n", g, i-len(group), full, top, passed, alt)
	}
	return out
}
func rescueFit() []sample {
	var set []sample
	load("calibration", &set)
	for j := range 12 {
		var s []sample
		if j < 6 {
			load(extendedShard(j), &s)
		} else {
			load(broadShard(j-6), &s)
		}
		for _, r := range s {
			copy := sample{}
			for k := 0; k < r.Tail; k += 8 {
				copy.Hidden = append(copy.Hidden, r.Hidden[k*d:][:d]...)
				copy.Tail++
			}
			set = append(set, copy)
		}
	}
	return set
}
func rescueStudy() {
	var dev, other []sample
	load("dev", &dev)
	groups := testGroups()
	for i := 6; i < 8; i++ {
		var tmp []sample
		load(extendedShard(i), &tmp)
		other = append(other, tmp...)
	}
	groups = append(groups, dev[6:], other)
	ids := frozenGate()
	emb := model()[q.Emb]
	v := rescueCases(emb, ids, groups)
	save("probe-miss", v)
	var old []float32
	load("basis", &old)
	modern := subspace(rescueFit(), 192)
	save("basis-fit", modern)
	for a, basis := range [][]float32{old, modern} {
		if len(os.Args) > 2 && a == 0 {
			continue
		}
		var queries []float32
		for _, r := range v {
			queries = append(queries, r.Vector...)
		}
		for _, rank := range []int{64, 96, 128, 160, 192} {
			w := make([]float32, pieces*rank)
			h := make([]float32, len(v)*rank)
			product(emb[:pieces*d], basis[:rank*d], w, pieces, rank, d)
			approxQ4(w)
			product(queries, basis[:rank*d], h, len(v), rank, d)
			const B = 128
			scores := make([]float32, B*pieces)
			cold := ids[6144:]
			n := len(groups)
			acc := make([][2][9]int, n)
			for offset := 0; offset < len(v); offset += B {
				b := min(B, len(v)-offset)
				product(h[offset*rank:][:b*rank], w, scores, b, pieces, rank)
				for i, r := range v[offset : offset+b] {
					if r.Passed {
						continue
					}
					sc := scores[i*pieces:][:pieces]
					for side, id := range []int{r.ID, r.Alt} {
						if id < 0 {
							continue
						}
						var pos, collide int
						best := float32(math.Inf(-1))
						lane := id % 192
						for _, j := range cold {
							if sc[j] > sc[id] || sc[j] == sc[id] && j < id {
								pos++
								if j%192 == lane {
									collide++
								}
							}
							best = max(best, sc[j])
						}
						g := &acc[r.Group][side]
						g[0]++
						for l, cut := range []int{16, 64, 192, 384, 768} {
							if pos >= cut {
								g[1+l]++
							}
						}
						if collide > 0 {
							g[6]++
						}
						if collide > 1 {
							g[7]++
						}
						if best-sc[id] > 4 {
							g[8]++
						}
					}
				}
			}
			for g, pair := range acc {
				fmt.Printf("fit=%d rank=%d group=%d top(n,miss@16/64/192/384/768/lane1/lane2/gap4)=%v runner=%v\n", a, rank, g, pair[0], pair[1])
			}
		}
	}
}
