//go:build qwenstudy

package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"os"
	"slices"
	"strconv"
)

func readInt(i, def int) int {
	if i >= len(os.Args) {
		return def
	}
	n, e := strconv.Atoi(os.Args[i])
	check(e)
	return n
}
func frequency(batches int) []int {
	return freqCount(batches, 0)
}
func freqCount(batches, more int) []int {
	if batches < 0 || batches > 12 || more < 0 || more > 8 {
		panic("hold back last shard")
	}
	counts := make([]int, pieces)
	for i := -1; i < batches+more; i++ {
		var set []sample
		if i < 0 {
			load("calibration", &set)
		} else if i >= batches {
			load(extendedShard(i-batches), &set)
		} else {
			load(shard(i), &set)
		}
		for _, s := range set {
			for _, x := range s.IDs {
				counts[x]++
			}
			for _, x := range s.Top {
				counts[x] += 5
			}
			for _, x := range s.Runner {
				counts[x] += 2
			}
		}
	}
	for i := 0; i < 256; i++ {
		counts[i] += 1 << 29
	}
	for i := 151643; i < pieces; i++ {
		counts[i] += 1 << 29
	}
	ids := make([]int, pieces)
	distinct := 0
	for i, v := range counts {
		ids[i] = i
		if v > 0 {
			distinct++
		}
	}
	slices.SortFunc(ids, func(a, b int) int {
		if x := cmp.Compare(counts[b], counts[a]); x != 0 {
			return x
		}
		return cmp.Compare(a, b)
	})
	fmt.Printf("teacher_batches=%d nonzero_ids=%d\n", batches, distinct)
	return ids
}
func freqFile(ids []int, n int) {
	if n < 384 || n%128 != 0 || n > 30720 {
		panic("number of rows")
	}
	list := slices.Clone(ids[:n])
	slices.Sort(list)
	var out []byte
	for _, id := range list {
		out = binary.LittleEndian.AppendUint32(out, uint32(id))
	}
	name := fmt.Sprintf("%s/freq-%d.bin", work, n)
	check(os.WriteFile(name, out, 0644))
	fmt.Printf("rows=%d ids=%s sha256=%x\n", n, name, sha256.Sum256(out))
}

type pairScores struct{ a, b int }

func (s *pairScores) push(sc []float32, id int) {
	better := func(j int) bool { return j < 0 || sc[id] > sc[j] || (sc[id] == sc[j] && id < j) }
	if better(s.a) {
		s.b, s.a = s.a, id
	} else if id != s.a && better(s.b) {
		s.b = id
	}
}

type obs struct {
	row                int
	hit1, hit2         bool
	score, gap, excess float32
}

func collectFreq(m q.Model, set []sample, ids, sizes []int) [][]obs {
	rank := make([]int, len(ids))
	for i, id := range ids {
		rank[id] = i
	}
	out := make([][]obs, len(sizes))
	for _, s := range set {
		y := make([]float32, s.Tail*q.V)
		product(s.Hidden, m[q.Emb], y, s.Tail, q.V, q.D)
		have := make([]bool, pieces)
		var hist []int
		step := func(id int) {
			if !have[id] {
				have[id] = true
				hist = append(hist, id)
			}
		}
		for _, id := range s.IDs[:len(s.IDs)-s.Tail] {
			step(id)
		}
		for i := range s.Tail {
			sc := y[i*q.V:][:pieces]
			a, b := top(sc)
			cur := pairScores{-1, -1}
			var avg float32
			for _, v := range sc[:256] {
				avg += v / 256
			}
			start := 0
			for j, n := range sizes {
				for _, id := range ids[start:n] {
					cur.push(sc, id)
				}
				start = n
				p := cur
				extra := 0
				for _, x := range hist {
					if rank[x] >= n {
						p.push(sc, x)
						extra++
					}
				}
				out[j] = append(out[j], obs{n + 128*((extra+127)/128), a == p.a, a == p.a && b == p.b, sc[p.a], sc[p.a] - sc[p.b], sc[p.a] - avg})
			}
			step(s.IDs[len(s.IDs)-s.Tail+i])
		}
	}
	return out
}
func freqStudy() {
	batches := readInt(2, 12)
	ids := frequency(batches)
	sizes := []int{1536, 3072, 6144, 9216, 12288, 15360, 21504, 30720}
	for _, n := range sizes {
		freqFile(ids, n)
	}
	if len(os.Args) > 3 && os.Args[3] == "export" {
		return
	}
	var data []sample
	load("dev", &data)
	m := model()
	groups := [][]sample{data[:2], data[2:5], data[5:6], data[6:]}
	names := []string{"pair", "other", "lru", "windows", "unseen-teacher"}
	if batches == 12 {
		var extra []sample
		load(shard(12), &extra)
		groups = append(groups, extra)
	}
	for i, group := range groups {
		fmt.Printf("set=%s\n", names[i])
		for j, vs := range collectFreq(m, group, ids, sizes) {
			minScore, maxScore, minExcess, maxExcess := float32(1e6), float32(-1e6), float32(1e6), float32(-1e6)
			var maxGap float32
			for _, x := range vs {
				minScore = min(minScore, x.score)
				minExcess = min(minExcess, x.excess)
				if !x.hit1 {
					maxScore = max(maxScore, x.score)
					maxGap = max(maxGap, x.gap)
					maxExcess = max(maxExcess, x.excess)
				}
			}
			fmt.Printf("base=%d n=%d min_score=%.2f min_excess=%.2f miss_max_score=%.2f miss_max_gap=%.2f miss_max_excess=%.2f\n", sizes[j], len(vs), minScore, minExcess, maxScore, maxGap, maxExcess)
			for _, v := range [][3]float32{{0, 0, 0}, {0, 0, .5}, {14, 0, .25}, {16, 0, .25}, {18, 0, .25}, {20, 0, .25}, {0, 10, .25}, {0, 12, .25}, {0, 14, .25}, {0, 16, .25}, {0, 18, .25}, {0, 20, .25}, {21, 0, .25}, {22, 0, .25}, {23, 0, .25}, {24, 0, .25}, {25, 0, .25}, {26, 0, .25}, {22, 21, .5}, {23, 21, .5}, {23, 22, 1}, {24, 23, .25}} {
				hit, topTwo, rows, full := 0, 0, 0, 0
				for _, x := range vs {
					fallback := x.score < v[0] || x.excess < v[1] || x.gap < v[2]
					if x.hit1 || fallback {
						hit++
					}
					if x.hit2 || fallback {
						topTwo++
					}
					rows += x.row
					if fallback {
						rows += q.V
						full++
					}
				}
				fmt.Printf("  score=%.1f excess=%.1f gap=%.2f missed=%d lost2=%d full=%d rows=%.2f\n", v[0], v[1], v[2], len(vs)-hit, len(vs)-topTwo, full, float64(rows)/float64(len(vs)))
			}
		}
	}
}
