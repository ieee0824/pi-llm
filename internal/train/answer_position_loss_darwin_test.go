//go:build darwin && cgo && metal && pixelsampler

package train

import (
	_ "embed"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

const (
	apRoot    = "build/answer-position/"
	apArchive = "experiments/2026-12-22-answer-position/"
	apScale   = 4
	apStride  = 8192
	apLayer   = 3
	apSteps   = 4096
)

//go:embed testdata/answer_position.metal
var apMetal string

func apPosition(h crGroup, k int) int {
	text, answer := h.prompt(k), h.answer(k)
	if strings.Count(text, answer) != 1 {
		panic("ambiguous correct name")
	}
	return utf8.RuneCountInString(text[:strings.Index(text, answer)])
}

// Only the experiment encodes extra information in the teacher label.
// It never enters the embedding lookup, the query, or the sampler.
// code 1: answer CE only, code 2..65: CE and a shifted attention target.
func apTargets(c pixelCodec, h crGroup, point bool) ([][]symbol, [][]symbol, []int) {
	rows, mask := crQuestions(c, h)
	targets := make([][]symbol, 4)
	for k, seq := range rows {
		start := apPosition(h, k)
		targets[k] = slices.Clone(seq)
		for j := mask[k]; j < len(seq); j++ {
			code := 1
			if j < len(seq)-1 {
				pos := start + j - mask[k]
				if pos >= mask[k]-1 || pos+1 > j-1 || seq[pos] != seq[j] {
					panic("invalid pointer")
				}
				if point {
					code = 2 + pos
				}
			} else if seq[j][0] != c.ids['。'] {
				panic("terminator")
			}
			id := seq[j][0]
			if id < 256 || id >= 4352 {
				panic("answer alphabet")
			}
			targets[k][j][0] = code*apStride + id
		}
	}
	return rows, targets, mask
}

func apDevice(t *testing.T) *metalDevice {
	orig := shaders
	defer func() { shaders = orig }()
	patch := func(marker, replace string) {
		if strings.Count(shaders, marker) != 1 {
			t.Fatal("kernel anchor", marker)
		}
		shaders = strings.Replace(shaders, marker, replace, 1)
	}
	// Plain CE losses and hits remain unscaled in the statistics buffer.
	// A letter can have CE weight 4 without a pointer, including 。.
	const ce = "    uint best=0;\n    for(uint j=1;j<v;j++)"
	const endCE = "    P(4)[i]=best==uint(target)?1:0;"
	const attention = "\n}\nOP(kvG) {"
	patch(ce, "    bool answer=target>=AP_STRIDE;\n    if(answer) target%=AP_STRIDE;\n"+ce)
	patch(endCE, endCE+"\n    if(answer) for(uint j=0;j<v;j++) P(2)[b+j]*=AP_SCALE;")
	patch(attention, "\n"+apMetal+attention)
	shaders = fmt.Sprintf("#define AP_SCALE %.1ff\n#define AP_STRIDE %d\n", float64(apScale), apStride) + shaders
	return ulDevice(t)
}

// The reverse pass visits last-layer odd/even outputs before the
// preceding sweeps. Match the forward offsets
// too, to guard against silently supervising the wrong subgraph.
func apWire(g *metalDevice, m *model, c pixelCodec, n int) [2]int {
	old := g.graph
	if old == nil || old.rows != n*64 || old.length != 64 || old.pixelMode != c.Mode || old.loop != c.Loop || old.query != m.query || old.shape != m.shape {
		mustWiki(g.prepare(m, n, 64, 0, c))
	}
	var ret [2]int
	order := make([]instruction, 0, 36)
	for _, v := range g.forward[:g.inferenceEnd] {
		if v.name == op("scores", 0).name {
			order = append(order, v)
		}
	}
	if m.depth != 5 || m.h != 8 || m.d != 96 || m.shift != 0 || c.Loop != "W2" || len(order) != 36 {
		panic("expected the trimmed two-pass graph")
	}
	i := 0
	for j := g.inferenceEnd; j < len(g.forward); j++ {
		v := &g.forward[j]
		if v.name != op("scoresG", 0).name {
			continue
		}
		forward := order[len(order)-1-i]
		if forward.args[2] != v.args[3] || forward.args[6] != v.args[8] {
			panic("attention order")
		}
		if i == 4-apLayer || i == 9-apLayer {
			lane := int(v.args[8])
			if (i < 5 && lane != 2) || (i >= 5 && lane != 1) {
				panic("parity")
			}
			if old != g.graph {
				v.args[9] = op("link", 0, g.labels).args[0]
			}
			if int(v.args[9]) != g.labels {
				panic("missing labels")
			}
			ret[lane-1] = int(v.args[3])
		} else if v.args[9] != 0 {
			panic("extra link")
		}
		i++
	}
	if i != len(order) || ret[0] == 0 || ret[1] == 0 {
		panic("tap")
	}
	return ret
}

type apHead struct {
	Correct, Count    int
	Probability, Loss float64
}

func (a *apHead) add(b apHead) {
	a.Correct += b.Correct
	a.Count += b.Count
	a.Probability += b.Probability
	a.Loss += b.Loss
}
func apSelect(p []float32, pos int) apHead {
	val := float64(p[pos])
	if val < 0 || val > 1 || !finite(val) {
		panic("probability")
	}
	return apHead{qBool(slices.Index(p, slices.Max(p)) == pos), 1, val, -math.Log(math.Max(val, 1e-40))}
}
func apBatch(g *metalDevice, m *model, c pixelCodec, clean [][]symbol, h crGroup, extra []ulNegative, point bool) (metrics, metrics, metrics, apHead) {
	if len(clean) != 6 || len(extra) != 0 && len(extra) != 2 {
		panic("batch")
	}
	rows, tags, mask := apTargets(c, h, point)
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
	for i := range g.rows {
		label := int(g.mem[g.labels+i])
		switch {
		case label >= 0:
			dst := &good
			if label >= apStride {
				dst = &answer
				k, t := i/64-6, i%64
				if k < 0 || k >= 4 {
					panic("batch offset")
				}
				if t+2 < len(rows[k]) {
					start := ptrs[t%2] + (i/2)*(m.d/m.h)*64
					target := apPosition(h, k) + 1 + t + 1 - mask[k]
					look.add(apSelect(g.mem[start:start+t+1], target))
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
	if all.n != good.n+answer.n || good.n != 384 || answer.n != 4*(utf8.RuneCountInString(h.Names[0])+1) || look.Count != answer.n-4 || pen.n != 2*len(extra) || !finite(pen.loss) || pen.loss < 0 {
		panic("labels")
	}
	return good, answer, pen, look
}

// A separate scalar derivative at the selected causal dot products.
// No shader offsets, packed rows, or encoded teacher labels are used.
func apQuery(tr *tape, q vec, past []kv, h, pos int, useLoss bool) apHead {
	scale := float32(1 / math.Sqrt(float64(h)))
	p := make([]float32, len(past))
	for j, v := range past {
		p[j] = scale * dot(q.x[:h], v.k.x[:h])
	}
	softmax(p)
	r := apSelect(p, pos)
	if useLoss {
		tr.push(func() {
			for j, v := range past {
				a := p[j]
				if j == pos {
					a--
				}
				axpy(q.g[:h], v.k.x[:h], scale*a*apScale)
				axpy(v.k.g[:h], q.x[:h], scale*a*apScale)
			}
		})
	}
	return r
}

// Reproduce only the second pass and intercept its last two sweeps.
// A reference over the full (unpadded) sequence checks the graph's
// two parity lanes as well as the shift by the boundary vector.
func apLast(tr *tape, m *model, x []vec, context, start, nameLength int, point bool) ([]vec, [2]apHead) {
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
	var info [2]apHead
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
				if layer == apLayer && sweep >= 2 && offset >= 0 && offset < nameLength {
					info[offset] = apQuery(tr, q, past, m.h, start+offset+1, point)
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
func apReference(m *model, c pixelCodec, h crGroup, point bool) (metrics, apHead) {
	m.clear()
	var ans metrics
	var head apHead
	rows, ctx := crQuestions(c, h)
	for k, seq := range rows {
		tr := &tape{}
		x := make([]vec, len(seq)-1)
		for i := range x {
			x[i] = c.input(m, tr, seq[i])
		}
		x = m.runCyclic(tr, x, 0, c.Loop, 0)
		y, focus := apLast(tr, m, x, ctx[k], apPosition(h, k), len(seq)-ctx[k]-1, point)
		for _, a := range focus {
			head.add(a)
		}
		for i := ctx[k] - 1; i < len(y); i++ {
			logits := tr.linear(m.emb, tr.norm(m.final, y[i]))
			loss, hit := crossEntropy(logits, seq[i+1][0])
			ans.loss += loss
			ans.hits += qBool(hit)
			ans.n++
			for j := range logits.g {
				logits.g[j] *= apScale
			}
		}
		tr.back()
	}
	return ans, head
}

func TestAnswerPositionLoss(t *testing.T) {
	if os.Getenv("POINT_CHECK") != "1" {
		t.Skip("POINT_CHECK=1")
	}
	t.Chdir("../..")
	c, g := pgCodec(t), apDevice(t)
	clean := pgRead(t, c, "train")[1][:6]
	a, b, r := pgInit(c, 773, 320), pgInit(c, 773, 320), pgInit(c, 773, 320)
	groups := crMaterial("train")
	for _, idx := range []int{0, 331, 656, 999} {
		h := groups[idx]
		for _, point := range []bool{false, true} {
			extra := []ulNegative{ulMark(clean[2], 18, 19), ulMark(clean[3], 50, 63)}
			if idx%2 == 0 {
				extra = nil
			}
			natural, neg := ulReference(a, c, clean, extra)
			ans, head := apReference(r, c, h, point)
			for _, key := range a.names {
				for i, v := range r.w[key].g {
					a.w[key].g[i] += v
				}
			}
			good, answer, pen, tap := apBatch(g, b, c, clean, h, extra, point)
			if ans.n != answer.n || math.Abs(ans.loss-answer.loss) > .001 ||
				neg.n != pen.n || math.Abs(neg.loss-pen.loss) > .00003 ||
				tap.Count != head.Count || math.Abs(tap.Loss-head.Loss) > .002 || math.Abs(tap.Probability-head.Probability) > .0001 {
				t.Fatal("test", idx, point, ans, answer, neg, pen, tap, head)
			}
			_, diff, _ := compareMetal(t, a, b, natural, good)
			fmt.Printf("kind=%s point=%t answers=%d pointers=%d negative=%d rel=%.8g head_delta=%.8g\n", h.Kind, point, ans.n, head.Count, pen.n, diff, tap.Loss-head.Loss)
			if !(diff < .0001) {
				t.Fatal("gradient")
			}
		}
	}
}
