//go:build qwenstudy

package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
)

func classifyStudy() {
	var sets [7][]marginRow
	for i := range 13 {
		var data tails
		load(fmt.Sprintf("margins-%02d", i), &data)
		k := min(i, 5)
		if i >= 11 {
			k = 6
		}
		sets[k] = append(sets[k], data[1]...)
	}
	var train []screenDatum
	for _, r := range sets[5] {
		train = append(train, screenDatum{r.F, r.Miss, r.Alt})
	}
	if len(os.Args) > 2 && os.Args[2] == "cost" {
		calibrateTail(sets, train)
		return
	}
	type bound struct {
		m            riskFit
		limit, scale float64
	}
	var ensemble []bound
	for t, use := range [][]int{
		{0, 10, 13, 15, 16, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28},
		{0, 10, 13, 15, 16, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 3, 6, 8, 11, 12, 14},
		{0, 10, 13, 15, 16, 18, 19, 21, 22, 24, 25, 27, 28},
	} {
		for _, c := range []float64{0, 1, 30, 1000, 30000} {
			var m riskFit
			if c == 0 {
				m = fitTail(sets[5], use, 500)
			} else {
				m = weightedRisk(train, use, 1, c)
				for j := range m.W {
					m.W[j] *= -1
				}
			}
			limit := -1e30
			for _, group := range sets {
				for _, r := range group {
					if r.Miss {
						limit = max(limit, m.score(r.F))
					}
				}
			}
			var sum float64
			for _, r := range sets[5] {
				s := m.score(r.F) - limit
				sum += s * s
			}
			scale := math.Sqrt(sum / float64(len(sets[5])))
			fmt.Printf("t=%d c=%g limit=%.8g rms=%.5g params=%v\n", t, c, limit, scale, m.W)
			b := bound{m, limit, scale}
			if t == 0 {
				ensemble = append(ensemble, b)
			}
			for _, mode := range []int{0, 1} {
				if mode == 1 && t != 0 {
					continue
				}
				list := []bound{b}
				if mode == 1 {
					list = ensemble
				}
				fmt.Printf("t=%d c=%.0f combine=%d full%%", t, c, mode)
				for _, group := range sets {
					miss, back := 0, 0
					for _, r := range group {
						done := false
						for _, b := range list {
							if b.m.score(r.F) > b.limit+.025*b.scale {
								done = true
								break
							}
						}
						if !done {
							back++
						} else if r.Miss {
							miss++
						}
					}
					if miss != 0 {
						panic("threshold")
					}
					fmt.Printf(" %.2f", 100*float64(back)/float64(len(group)))
				}
				fmt.Println()
			}
		}
	}
}

func calibrateTail(sets [7][]marginRow, train []screenDatum) {
	use := []int{0, 10, 13, 15, 16, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28}
	for _, p := range []int{30000, 100000, 300000, 1000000, 3000000} {
		m := weightedRisk(train, use, 1, float64(p))
		a := make([]float32, len(m.W))
		for i, x := range m.W {
			a[i] = -float32(x)
		}
		score := func(v []float32) float32 {
			y := a[0]
			for j, k := range use {
				y += v[k] * a[j+1]
			}
			return y
		}
		worst := float32(-1e20)
		for _, rows := range sets {
			for _, r := range rows {
				if r.Miss {
					worst = max(worst, score(r.F))
				}
			}
		}
		var sq float64
		for _, r := range sets[5] {
			d := float64(score(r.F) - worst)
			sq += d * d
		}
		rms := math.Sqrt(sq / float64(len(sets[5])))
		limit := worst + float32(.025*rms)
		var wire []byte
		for _, x := range append(a, limit) {
			wire = binary.LittleEndian.AppendUint32(wire, math.Float32bits(x))
		}
		check(os.WriteFile(fmt.Sprintf("%s/risk-%d.bin", work, p), wire, 0644))
		fmt.Printf("cost=%d limit=%.7g rms=%.5g weights=%v\n", p, limit, rms, a)
		for _, shift := range []float32{0, -.5, -1, -1.5} {
			fmt.Printf("p=%d shift=%+.1f fallback%%/miss/other", p, shift)
			for _, rows := range sets {
				back, lost, alt := 0, 0, 0
				for _, r := range rows {
					if score(r.F) <= limit+shift {
						back++
					} else if r.Miss {
						lost++
					} else if r.Alt {
						alt++
					}
				}
				fmt.Printf(" %.2f/%d/%d", 100*float64(back)/float64(len(rows)), lost, alt)
			}
			fmt.Println()
		}
	}
}
