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

const laneRows = 149760
const laneWidth = 128

type laneTable struct {
	basis, table []float32
	fixed        []bool
}

func buildLanes(emb []float32, ids []int, source string) laneTable {
	raw := read(source)
	if len(raw) != laneWidth*d*4 {
		panic("basis size")
	}
	t := laneTable{make([]float32, len(raw)/4), make([]float32, laneRows*laneWidth), make([]bool, pieces)}
	for i := range t.basis {
		t.basis[i] = math.Float32frombits(q.LE.Uint32(raw[i*4:]))
	}
	fmt.Printf("basis=%x rows=%d width=%d lane=192 depth=2\n", sha256.Sum256(raw), laneRows, laneWidth)
	product(emb[:laneRows*d], t.basis, t.table, laneRows, laneWidth, d)
	approxQ4(t.table)
	for _, id := range ids[:6144] {
		t.fixed[id] = true
		if id < laneRows {
			clear(t.table[id*laneWidth:][:laneWidth])
		}
	}
	return t
}

// Exact lane assignment and exclusion set, with Accelerate's dot product and
// float rounding. Only score the lane corresponding to the missing ID.
func (t *laneTable) rank(id int, v []float32) int {
	if id >= laneRows || t.fixed[id] {
		return 1
	}
	dot := func(i int) float32 {
		var s float32
		for j, w := range t.table[i*laneWidth:][:laneWidth] {
			s += w * v[j]
		}
		return s
	}
	best := dot(id)
	rank := 1
	for i := id % 192; i < laneRows; i += 192 {
		val := dot(i)
		if val > best || val == best && i < id {
			rank++
			if rank > 2 {
				return rank
			}
		}
	}
	return rank
}

type omissions struct{ miss, runner, any, lost, changed int }

func (o *omissions) add(a, b bool) {
	if a {
		o.miss++
	}
	if b {
		o.runner++
	}
	if a || b {
		o.any++
	}
}
func (t *laneTable) report(emb []float32, ids []int, margin func([]float32) float32, group []sample, tag string) {
	rows := guardData(emb, group, ids, 6144)
	i, calls, raw1, raw2, disagree := 0, 0, 0, 0, 0
	var totals [4]omissions
	rescans := 0
	for _, s := range group {
		before := totals
		h := make([]float32, laneWidth*s.Tail)
		product(s.Hidden, t.basis, h, s.Tail, laneWidth, d)
		for j, u := range s.Top {
			r := rows[i]
			i++
			if j == 0 {
				continue
			}
			prefix := s.IDs[:len(s.IDs)-s.Tail+j]
			outside := func(id int) bool { return !t.fixed[id] && !slices.Contains(prefix, id) }
			a, b := outside(u), outside(s.Runner[j])
			if a {
				raw1++
			}
			if b {
				raw2++
			}
			if r.miss1 != a {
				disagree++
			}
			m := margin(r.scores)
			if m > 0 {
				totals[3].add(a, b)
				totals[0].add(a, b)
				totals[1].add(a, b)
			} else {
				if m < -10 {
					rescans++
				}
				calls++
			}
			v := h[j*laneWidth:][:laneWidth]
			if a {
				a = t.rank(u, v) > 2
			}
			if b {
				b = t.rank(s.Runner[j], v) > 2
			}
			if m <= 0 {
				if m >= -10 {
					totals[3].add(a, b)
				}
				totals[1].add(a, b)
			}
			totals[2].add(a, b)
		}
		for k := range totals {
			if totals[k].miss != before[k].miss {
				totals[k].lost++
			}
			if totals[k].any != before[k].any {
				totals[k].changed++
			}
		}
	}
	if i != len(rows) {
		panic("prefix count")
	}
	fmt.Printf("group=%s q=%d prefixes=%d search=%d raw_outside_1=%d raw_outside_2=%d ref_rounding=%d rescue_only=%d full_rescan=%d\n", tag, len(group), i-len(group), calls, raw1, raw2, disagree, calls-rescans, rescans)
	for k, label := range []string{"guard_then_full", "guard_then_search", "unconditional_search", "guard_search_recheck"} {
		o := totals[k]
		fmt.Printf(" group=%s mode=%s top1_excluded=%d runner_excluded=%d either=%d questions_top1=%d questions_either=%d\n", tag, label, o.miss, o.runner, o.any, o.lost, o.changed)
	}
}
func (t *laneTable) queryTransform(file string) {
	raw := read(file)
	if len(raw) != 4*len(t.basis) {
		panic("query size")
	}
	fmt.Printf("query=%x\n", sha256.Sum256(raw))
	for i := range t.basis {
		t.basis[i] = math.Float32frombits(q.LE.Uint32(raw[i*4:]))
	}
}
func auditGroups() [][]sample {
	var dev, other []sample
	load("dev", &dev)
	groups := testGroups()
	for i := 6; i < 8; i++ {
		var tmp []sample
		load(extendedShard(i), &tmp)
		other = append(other, tmp...)
	}
	return append(groups, dev[6:], other)
}
func auditStudy() {
	riskMode = true
	confirm := len(os.Args) > 2 && os.Args[2] == "confirm"
	source := work + "/basis128.bin"
	if confirm {
		source = studyDir + "/assets/basis128.bin"
	}
	ids := frozenGate()
	margin := frozenMargin()
	emb := model()[q.Emb]
	tab := buildLanes(emb, ids, source)
	if confirm {
		tab.queryTransform(studyDir + "/assets/query128.bin")
		var unseen []sample
		load(broadShard(7), &unseen)
		if len(unseen) != 64 {
			panic("unseen")
		}
		tab.report(emb, ids, margin, unseen, "broad7")
		return
	}
	if len(os.Args) > 2 {
		tab.queryTransform(work + "/" + os.Args[2] + "-x.bin")
	}
	for i, g := range auditGroups() {
		tab.report(emb, ids, margin, g, []string{"pair", "prior", "long512", "valid", "broad6", "source", "extended67"}[i])
	}
}
