//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

type apTest struct {
	crEval
	Focus [][4][2]apHead
}

func apModel(t *testing.T, arm string, seed int) (*model, pixelCodec, string) {
	if arm == "Fixed" || arm == "Joint" {
		return crModel(t, arm, seed)
	}
	name := pgName(arm, seed)
	p := apLoadRun(t, apRoot, name)
	m, c, e := loadPixel(apRoot + name)
	mustWiki(e)
	if m.count() != p.Params || m.query != queryValue || c.Loop != "W2" || c.Alphabet != pgCodec(t).Alphabet || p.Weight != pgHash(t, apRoot+name+".safetensors") {
		t.Fatal("parameters", name)
	}
	return m, c, p.Weight
}

// Recompute a single query in isolation. Do not append the teacher to the
// decoder used for the answer. Its logits use the normal inference path.
func apLook(d *pixelDecoder, z symbol, pos int) apHead {
	w := namesFork(d)
	tr := &tape{eval: true}
	x := w.c.input(w.m, tr, z)
	x = w.pass(tr, x, 0)
	turn := 2 + w.pos%2
	for l := 0; l <= apLayer; l++ {
		q := tr.rotate(w.m.projectQuery(tr, x, l, 1), w.m.h, w.pos)
		past := w.cache[1][turn][l%2]
		if l == apLayer {
			return apQuery(tr, q, past, w.m.h, pos+1, false)
		}
		x = w.m.layer(tr, w.m.blocks[l], x, q, past)
	}
	panic("layer")
}
func apScore(m *model, c pixelCodec, h crGroup) ([4]crAnswer, [4]string, [4][2]apHead) {
	var a [4]crAnswer
	var reply [4]string
	var focus [4][2]apHead
	for i := 0; i < 4; i += 2 {
		prefix := strings.TrimSuffix(h.prompt(i), h.Ask[0])
		if !strings.HasPrefix(h.prompt(i+1), prefix) {
			panic("prefix")
		}
		src := decoder(m, c)
		for _, z := range c.encode(prefix) {
			src.push(z)
		}
		for j, q := range h.Ask {
			k := i + j
			d := namesFork(src)
			ids := c.encode(q)
			for _, z := range ids[:len(ids)-1] {
				d.push(z)
			}
			last := ids[len(ids)-1]
			// Preserve the full state after the prompt for ordinary continuation.
			answer := namesFork(d)
			logits := namesLogits(answer, last)
			out := crFree(answer, logits)
			reply[k] = out
			x, y := h.answer(k), h.foil(k)
			a[k] = crAnswerFor(x, y, out, crNLL(answer, logits, x), crNLL(answer, logits, y))
			start := apPosition(h, k)
			focus[k][0] = apLook(d, last, start)
			if z := c.encode(x); len(z) == 2 {
				focus[k][1] = apLook(answer, z[0], start+1)
			}
		}
	}
	return a, reply, focus
}

func apAnswers(t *testing.T, dir, name string) apTest {
	var r apTest
	pgJSON(dir+name+"-reserve-answers.json", &r)
	groups := crMaterial("reserve")
	if r.Split != "reserve" || r.Model != name || len(r.Weight) != 64 || r.Input != crHash(groups) || len(r.Results) != len(groups) || len(r.Focus) != len(groups) || len(groups) != 384 {
		t.Fatal("scores", name)
	}
	for i, g := range groups {
		for j, aa := range r.Focus[i] {
			for k, a := range aa {
				if k >= utf8.RuneCountInString(g.answer(j)) {
					if a != (apHead{}) {
						t.Fatal("extra letter", i, j)
					}
					continue
				}
				if a.Count != 1 || a.Correct < 0 || a.Correct > 1 || a.Probability < 0 || a.Probability > 1 || !finite(a.Loss+a.Probability) || math.Abs(a.Loss+math.Log(math.Max(a.Probability, 1e-40))) > 1e-10 {
					t.Fatal("focus", i, j, k)
				}
			}
		}
	}
	return r
}

func apAssess(t *testing.T, m *model, c pixelCodec, name, weight string) {
	stem := apRoot + name + "-reserve"
	if _, e := os.Stat(stem + "-answers.json"); e == nil {
		if apAnswers(t, apRoot, name).Weight != weight {
			t.Fatal("answer model")
		}
		fmt.Println("checked", stem)
		return
	} else if !os.IsNotExist(e) {
		t.Fatal(e)
	}
	start := time.Now()
	gs := crMaterial("reserve")
	v := apTest{crEval{name, weight, "reserve", crHash(gs), make([][4]crAnswer, len(gs))}, make([][4][2]apHead, len(gs))}
	local := make([][4]string, len(gs))
	pgParallel(len(gs), func(i int) { v.Results[i], local[i], v.Focus[i] = apScore(m, c, gs[i]) })
	var raw strings.Builder
	w := csv.NewWriter(&raw)
	mustWiki(w.Write([]string{"kind", "topic", "unit", "row", "prompt", "expected", "generated"}))
	exact, all, look := 0, 0, apHead{}
	for i, h := range gs {
		if i%32 == 0 {
			a, b := crScore(m, c, h)
			if a != v.Results[i] || b != local[i] {
				t.Fatal("different answers", name, i)
			}
		}
		ok := 0
		for k, out := range local[i] {
			if h.Kind < "E" {
				ok += qBool(v.Results[i][k].Exact)
				look.add(v.Focus[i][k][0])
			}
			mustWiki(w.Write([]string{h.Kind, h.Topic, fmt.Sprint(i), fmt.Sprint(k), h.prompt(k), h.answer(k) + namesStop, out}))
		}
		exact += ok
		all += qBool(ok == 4)
	}
	w.Flush()
	mustWiki(w.Error())
	mustWiki(os.WriteFile(stem+"-local.csv", []byte(raw.String()), 0644))
	mustWiki(saveJSON(stem+"-answers.json", v))
	if apAnswers(t, apRoot, name).Weight != weight {
		t.Fatal("save")
	}
	fmt.Printf("%s %s exact=%d/1024 all=%d/256 focus=%d/%d %.1fs\n", time.Now().Format(time.RFC3339), name, exact, all, look.Correct, look.Count, time.Since(start).Seconds())
}

func TestAnswerPositionEval(t *testing.T) {
	key := os.Getenv("POINT_EVAL")
	if key == "" {
		t.Skip("POINT_EVAL=42,77,123")
	}
	t.Chdir("../..")
	apInputs(t)
	c := pgCodec(t)
	crValidate(t, c)
	var rows [][]symbol
	rnRead(apRoot+"natural.jsonl", func(v namesExcerpt) { rows = append(rows, c.encode(v.Text)) })
	if len(rows) != 256 {
		t.Fatal("prose")
	}
	tri := rsIndex(t)
	arms := apArms
	if sub := os.Getenv("POINT_ARMS"); sub != "" {
		arms = strings.Split(sub, ",")
	}
	for _, seed := range ulSeed(key) {
		for _, arm := range arms {
			if !slices.Contains(apArms, arm) {
				t.Fatal(arm)
			}
			m, codec, w := apModel(t, arm, seed)
			name := pgName(arm, seed)
			mpScore(t, m, codec, tri, rows, name, "natural", w, apRoot, apManifest)
			apAssess(t, m, codec, name, w)
		}
	}
}

func TestAnswerPositionTrace(t *testing.T) {
	if os.Getenv("POINT_TRACE") == "" {
		t.Skip("POINT_TRACE=1")
	}
	t.Chdir("../..")
	m, c, _ := apModel(t, "Fixed", 42)
	var total int
	seen := make(map[string]bool)
	for _, h := range crMaterial("reserve") {
		key := h.Kind + h.Topic
		if seen[key] {
			continue
		}
		seen[key] = true
		a, b, got := apScore(m, c, h)
		expected, reply := crScore(m, c, h)
		if a != expected || b != reply {
			t.Fatal("free answer", key)
		}
		seq, ctx := crQuestions(c, h)
		for k, r := range seq {
			tr := &tape{eval: true}
			x := make([]vec, len(r)-1)
			for i := range x {
				x[i] = c.input(m, tr, r[i])
			}
			x = m.runCyclic(tr, x, 0, c.Loop, 0)
			_, full := apLast(tr, m, x, ctx[k], apPosition(h, k), len(r)-ctx[k]-1, false)
			for l, v := range full {
				g := got[k][l]
				if g.Correct != v.Correct || g.Count != v.Count || math.Abs(g.Probability-v.Probability) > 1e-7 || math.Abs(g.Loss-v.Loss) > 1e-5 {
					t.Fatal("mismatched trace", key, k, l, v, g)
				}
				total += g.Count
			}
		}
	}
	if len(seen) != 24 || total != 176 {
		t.Fatal("trace coverage", len(seen), total)
	}
	fmt.Println("same free generation and forced positions", len(seen)*4, total)
}
