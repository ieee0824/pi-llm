//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"math"
	"os"
	"slices"
	"testing"
)

// The same Metal program can train a complete paragraph. Unmarked
// words after the prefix receive ordinary cross entropy. The seven
// marked tokens receive the answer weight, optionally with a pointer.
func stBatch(g *metalDevice, m *model, c pixelCodec, clean [][]symbol, h stScene, extra []ulNegative, point bool) (metrics, metrics, metrics, apHead) {
	if len(clean) != 6 || len(extra) != 0 && len(extra) != 2 {
		panic("batch")
	}
	rows, tags, mask := stTargets(c, h, point)
	n := len(clean) + 4 + len(extra)
	ptrs := apWire(g, m, c, n)
	a, b := append(slices.Clone(clean), rows...), append(slices.Clone(clean), tags...)
	ctx := make([]int, n)
	for i := range ctx {
		ctx[i] = 1
	}
	copy(ctx[6:], mask)
	for _, z := range extra {
		a = append(a, z.Input)
		b = append(b, z.Labels)
	}
	all, e := g.pixelTargets(m, c, a, b, ctx, true)
	mustWiki(e)
	var good, answer, pen metrics
	var look apHead
	positions := [4]map[int]int{}
	for k := range positions {
		positions[k] = h.positions(k)
	}
	for i := range g.rows {
		label := int(g.mem[g.labels+i])
		switch {
		case label >= 0:
			dst := &good
			if i >= 6*64 {
				dst = &answer
				k, t := i/64-6, i%64
				if k < 0 || k >= 4 || t+1 < mask[k] {
					panic("story offset")
				}
				if pos, ok := positions[k][t+1-mask[k]]; ok {
					if label/apStride != 1+qBool(point)*(pos+1) {
						panic("wrong target code")
					}
					start := ptrs[t%2] + (i/2)*(m.d/m.h)*64
					look.add(apSelect(g.mem[start:start+t+1], pos+1))
				} else if label >= apStride {
					panic("ordinary target")
				}
			}
			dst.n++
			dst.loss += float64(g.mem[g.losses+i])
			dst.hits += int(g.mem[g.hits+i])
		case label < -1:
			pen.n++
			pen.loss += float64(g.mem[g.losses+i]) / ulWeight
		}
	}
	if all.n != good.n+answer.n || good.n != 384 || answer.n != 100 || look.Count != 28 || pen.n != 2*len(extra) || !finite(pen.loss) || pen.loss < 0 {
		panic("labels")
	}
	return good, answer, pen, look
}

// CPU reference for a noncontiguous set of supervised positions.
func stLast(tr *tape, m *model, x []vec, context int, positions map[int]int, point bool) ([]vec, apHead) {
	n, boundary, d := len(x), m.w["boundary"], m.d/2
	var keys [2][]kv
	for side := range 2 {
		keys[side] = make([]kv, n)
		keys[side][0] = kv{boundary.part(side*d, d), boundary.part((side+2)*d, d)}
	}
	for i, a := range x[:n-1] {
		pair := m.pool(tr, [5]vec{a, a, a, a, a}, i, 1)
		for side := range 2 {
			keys[side][i+1] = pair[side]
		}
	}
	out := make([]vec, n)
	var info apHead
	for sweep := range 4 {
		next := [2][]kv{slices.Clone(keys[0]), slices.Clone(keys[1])}
		for i := sweep % 2; i < n; i += 2 {
			a := x[i]
			var states [5]vec
			for layer, w := range m.blocks {
				states[layer] = a
				q := tr.rotate(m.projectQuery(tr, a, layer, 1), m.h, i)
				past := keys[layer%2][:i+1]
				offset := i + 1 - context
				if pos, ok := positions[offset]; ok && layer == apLayer && sweep >= 2 {
					info.add(apQuery(tr, q, past, m.h, pos+1, point))
				}
				a = m.layer(tr, w, a, q, past)
			}
			if sweep >= 2 {
				out[i] = a
			}
			if sweep < 3 && i+1 < n {
				pair := m.pool(tr, states, i, 1)
				for side := range 2 {
					next[side][i+1] = pair[side]
				}
			}
		}
		keys = next
	}
	return out, info
}
func stReference(m *model, c pixelCodec, h stScene, point bool) (metrics, apHead) {
	m.clear()
	var ans metrics
	var head apHead
	rows, ctx := [][]symbol{}, []int{}
	for i := range 4 {
		rows = append(rows, c.encode(h.prompt(i)+h.answer(i)))
		ctx = append(ctx, len(c.encode(h.prompt(i))))
	}
	for k, seq := range rows {
		tr := &tape{}
		x := make([]vec, len(seq)-1)
		for i := range x {
			x[i] = c.input(m, tr, seq[i])
		}
		x = m.runCyclic(tr, x, 0, c.Loop, 0)
		sites := h.positions(k)
		y, focus := stLast(tr, m, x, ctx[k], sites, point)
		head.add(focus)
		for i := ctx[k] - 1; i < len(y); i++ {
			logits := tr.linear(m.emb, tr.norm(m.final, y[i]))
			loss, hit := crossEntropy(logits, seq[i+1][0])
			ans.loss += loss
			ans.hits += qBool(hit)
			ans.n++
			if _, ok := sites[i+1-ctx[k]]; ok {
				for j := range logits.g {
					logits.g[j] *= apScale
				}
			}
		}
		tr.back()
	}
	return ans, head
}

func TestReturnStoryLoss(t *testing.T) {
	if os.Getenv("ST_CHECK") != "1" {
		t.Skip("ST_CHECK=1")
	}
	t.Chdir("../..")
	c, g := pgCodec(t), apDevice(t)
	clean := pgRead(t, c, "train")[1][:6]
	a, b, r := pgInit(c, 773, 320), pgInit(c, 773, 320), pgInit(c, 773, 320)
	groups := stOrder(42)
	for idx := range 4 {
		h := groups[idx]
		h.Form = idx
		h.Gap = stGaps[3]
		h.Cue = 1
		if idx < 2 {
			h.Gap = stGaps[0]
		}

		for _, point := range []bool{false, true} {
			extra := []ulNegative{ulMark(clean[2], 18, 19), ulMark(clean[3], 50, 63)}
			if idx%2 == 0 {
				extra = nil
			}
			natural, neg := ulReference(a, c, clean, extra)
			ans, head := stReference(r, c, h, point)
			for _, key := range a.names {
				for i, v := range r.w[key].g {
					a.w[key].g[i] += v
				}
			}
			good, answer, pen, tap := stBatch(g, b, c, clean, h, extra, point)
			if ans.n != answer.n || math.Abs(ans.loss-answer.loss) > .001 ||
				neg.n != pen.n || math.Abs(neg.loss-pen.loss) > .00003 ||
				tap.Count != head.Count || math.Abs(tap.Loss-head.Loss) > .002 || math.Abs(tap.Probability-head.Probability) > .0001 {
				t.Fatal("test", idx, point, ans, answer, neg, pen, tap, head)
			}
			_, diff, _ := compareMetal(t, a, b, natural, good)
			fmt.Printf("form=%d point=%t length=%d answers=%d pointers=%d negative=%d rel=%.8g head_delta=%.8g\n", h.Form, point, len(c.encode(h.prompt(1)+h.answer(1))), ans.n, head.Count, pen.n, diff, tap.Loss-head.Loss)
			if !(diff < .0001) {
				t.Fatal("gradient")
			}
		}
	}
}
