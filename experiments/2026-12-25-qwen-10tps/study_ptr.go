//go:build qwenstudy

package main

import (
	"fmt"
	"os"
)

type proposed struct {
	token, copy, length, target int
	confidence                  float32
}

func suffixGuess(history []int) (length, id int) {
	for i := len(history) - 2; i >= 0; i-- {
		if history[i] != history[len(history)-1] {
			continue
		}
		n := 1
		for n < 12 && n <= i && history[i-n] == history[len(history)-1-n] {
			n++
		}
		if n > length {
			length = n
			id = history[i+1]
		}
	}
	return
}

func pointerStudy() {
	dst := "draft"
	if len(os.Args) > 2 {
		dst = os.Args[2]
	}
	var net draftModel
	load(dst, &net)
	hidD = len(net.W) / inD
	_ = wireMatrix(net.W, inD)
	_ = wireMatrix(net.H, hidD)
	var dev, valid []sample
	loadDraftData(dst, "dev", &dev)
	loadDraftData(dst, shard(12), &valid)
	full := [][]sample{dev[:2], dev[2:5], dev[5:6], valid}
	if len(os.Args) > 3 && os.Args[3] == "final" {
		var extra []sample
		loadDraftData(dst, extendedShard(8), &extra)
		full = append(full, extra)
	}
	blob := read("build/qwen/boot/model.sfm")
	for g, group := range full {
		var rows [][]proposed
		for _, s := range group {
			var data draftData
			data.add(blob, []sample{s})
			n := len(data.y)
			y := make([]float32, n*outD)
			if n == 0 {
				continue
			}
			reluNet(&net, data.x, make([]float32, n*hidD), y, n)
			row := make([]proposed, n)
			for i, r := range data.y {
				v := y[i*outD:][:outD]
				idx := soft(v)
				prefix := s.IDs[:len(s.IDs)-s.Tail+i+1]
				l, id := suffixGuess(prefix)
				row[i] = proposed{net.Out[idx], id, l, r, v[idx]}
			}
			rows = append(rows, row)
		}
		for _, cut := range []float32{.4, .5, .6, .75, .9} {
			for _, l := range []int{13, 4, 3, 2} {
				tot, tried, hit, alt, kept := 0, 0, 0, 0, 0
				for _, row := range rows {
					tot += len(row)
					for j := 0; j+1 < len(row); j++ {
						x := row[j]
						id := x.token
						copyUsed := false
						if id < 0 || x.confidence < cut {
							if x.length < l {
								continue
							}
							copyUsed = true
							id = x.copy
							alt++
						}
						tried++
						if id == x.target {
							hit++
							j++
							if copyUsed {
								kept++
							}
						}
					}
				}
				ms := (137.4*float64(tot-tried-hit) + 193.7*float64(tried) + 0.19*float64(hit)) / float64(tot)
				fmt.Printf("group=%d name=%s cutoff=%.2f suffix=%d n=%d tried=%d hit=%d copy=%d/%d fixed_cost=%.3f\n", g, dst, cut, l, tot, tried, hit, kept, alt, ms)
			}
		}
	}
}
