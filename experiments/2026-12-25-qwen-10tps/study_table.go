//go:build qwenstudy

package main

import (
	"crypto/sha256"
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"os"
	"slices"
)

func tableStudy() {
	var fit, dev, extra []sample
	load("calibration", &fit)
	load("dev", &dev)
	load(shard(12), &extra)
	ids := frequency(12)
	rank := make([]int, pieces)
	for j, id := range ids {
		rank[id] = j
	}
	for j := range 12 {
		var batch []sample
		load(shard(j), &batch)
		for _, p := range batch[:8] {
			fit = append(fit, p)
		}
	}
	// Use the same Q4 transform both to build the index and to evaluate a query.
	basis := subspace(fit, 192)
	basis = append(basis, make([]float32, 64*d)...)
	packed := wireMatrix(basis, d)
	check(os.WriteFile(work+"/basis.bin", packed, 0644))
	fmt.Printf("basis=%x\n", sha256.Sum256(packed))
	emb := model()[q.Emb]
	for _, r := range []int{96, 128, 192} {
		w := make([]float32, q.V*r)
		product(emb, basis, w, q.V, r, d)
		approxQ4(w)
		for kind, group := range [][]sample{dev[:2], dev[2:5], dev[5:6], dev[6:], extra} {
			var hist [3][2][]int
			for _, s := range group {
				var queries, rows []int
				for j := range s.Tail {
					h := s.IDs[:len(s.IDs)-s.Tail+j]
					if (rank[s.Top[j]] >= 1536 && !slices.Contains(h, s.Top[j])) || (rank[s.Runner[j]] >= 1536 && !slices.Contains(h, s.Runner[j])) {
						queries = append(queries, j)
					}
				}
				n := len(queries)
				if n == 0 {
					for which := range hist {
						for l := range 2 {
							hist[which][l] = append(hist[which][l], make([]int, s.Tail)...)
						}
					}
					continue
				}
				x := make([]float32, n*d)
				for i, j := range queries {
					copy(x[i*d:], s.Hidden[j*d:][:d])
				}
				h := make([]float32, n*r)
				product(x, basis, h, n, r, d)
				sc := make([]float32, n*q.V)
				product(h, w, sc, n, q.V, r)
				rows = make([]int, s.Tail)
				for i, j := range queries {
					rows[j] = i
				}
				for j := range s.Tail {
					prefix := s.IDs[:len(s.IDs)-s.Tail+j]
					for l, id := range []int{s.Top[j], s.Runner[j]} {
						place := 0
						if rank[id] >= 1536 && !slices.Contains(prefix, id) {
							scores := sc[rows[j]*q.V:][:pieces]
							place = 1
							for k, v := range scores {
								if v > scores[id] || v == scores[id] && k < id {
									place++
								}
							}
						}
						for a, base := range []int{1536, 3072, 6144} {
							val := place
							if rank[id] < base {
								val = 0
							}
							hist[a][l] = append(hist[a][l], val)
						}
					}
				}
			}
			for a, v := range hist {
				for l, pos := range v {
					slices.Sort(pos)
					fmt.Printf("r=%d set=%d base=%d which=%d n=%d max=%d", r, kind, 1536<<a, l, len(pos), pos[len(pos)-1])
					for _, k := range []int{0, 32, 64, 128, 256, 512, 1024} {
						i, _ := slices.BinarySearch(pos, k+1)
						fmt.Printf(" lost%d=%d", k, len(pos)-i)
					}
					fmt.Println()
				}
			}
		}
	}
}
