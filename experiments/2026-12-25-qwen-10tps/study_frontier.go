//go:build qwenstudy

package main

import (
	"crypto/sha256"
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"math"
	"os"
	"slices"
)

type safetyRow struct {
	delta float32
	wrong bool
	alt   bool
}

func frontierRows(emb []float32, ids []int, m int, set []sample, score func([]float32) float32) []safetyRow {
	raw := guardProbeData(emb, set, ids, m, 6144)
	var list []safetyRow
	pos := 0
	for _, s := range set {
		for _, x := range raw[pos+1 : pos+s.Tail] {
			list = append(list, safetyRow{score(x.scores), x.miss1, x.miss2})
		}
		pos += s.Tail
	}
	return list
}
func frontierStudy() {
	riskMode = true
	score := frozenMargin()
	ids := freqCount(12, 6)
	emb := model()[q.Emb]
	if len(os.Args) > 2 {
		m := readInt(2, 6144)
		if m < 6144 || m > 15360 || m%128 != 0 {
			panic("bad gate length")
		}
		i := readInt(3, 6)
		if i != 6 && i != 7 {
			panic("shard")
		}
		var held []sample
		load(broadShard(i), &held)
		g := frontierRows(emb, ids, m, held, score)
		for _, s := range os.Args[4:] {
			var c float32
			if _, e := fmt.Sscanf(s, "%f", &c); e != nil {
				panic(e)
			}
			showFrontier(m, c, [][]safetyRow{g})
		}
		return
	}
	var dev, valid []sample
	load("dev", &dev)
	load(shard(12), &valid)
	groups := [][]sample{dev[:2], dev[2:5], dev[5:6], dev[6:], valid}
	var extended []sample
	for i := 6; i < 8; i++ {
		var set []sample
		load(extendedShard(i), &set)
		extended = append(extended, set...)
	}
	groups = append(groups, extended)
	for _, m := range []int{6144, 9216, 12288, 15360} {
		b := slices.Clone(read(studyDir + "/assets/gate-6144.bin"))
		for _, t := range ids[6144:m] {
			b = q.LE.AppendUint32(b, uint32(t))
		}
		fmt.Printf("rows=%d gate=%x\n", m, sha256.Sum256(b))
		check(os.WriteFile(fmt.Sprintf("%s/expand-%d.bin", work, m), b, 0644))
		var data [][]safetyRow
		for _, g := range groups {
			data = append(data, frontierRows(emb, ids, m, g, score))
		}
		for _, target := range []float64{0, 0.001, 0.003, 0.01} {
			bound := float32(-1000)
			for j, g := range data {
				var missed []float32
				for _, r := range g {
					if r.wrong {
						missed = append(missed, r.delta)
					}
				}
				slices.Sort(missed)
				n := int(target * float64(len(g)))
				if j < 2 {
					n = 0
				}
				if n < len(missed) {
					bound = max(bound, missed[len(missed)-n-1])
				}
			}
			// Leave room for the different reduction order and round up on the
			// same 0.25 grid for every size. Do not fit the test prompt IDs.
			c := float32(math.Ceil((float64(bound)+.125)*4) / 4)
			fmt.Printf("limit=%g ", target)
			showFrontier(m, c, data)
		}
		for _, shift := range []float32{0, -2, -3, -4, -5, -6, -1000} {
			showFrontier(m, shift, data)
		}
	}
}
func showFrontier(m int, c float32, data [][]safetyRow) {
	fmt.Printf("n=%d shift=%+.3f full%%/miss/other", m, c)
	var cost float64
	for _, g := range data {
		back, lost, alt := 0, 0, 0
		for _, x := range g {
			if x.delta <= c {
				back++
				continue
			}
			if x.wrong {
				lost++
			}
			if x.alt {
				alt++
			}
		}
		fmt.Printf(" %.2f/%d/%d", 100*float64(back)/float64(len(g)), lost, alt)
		cost += float64(m+512)*.00025 + 30*float64(back)/float64(len(g))
	}
	fmt.Printf(" ms=%.3f\n", cost/float64(len(data)))
}
