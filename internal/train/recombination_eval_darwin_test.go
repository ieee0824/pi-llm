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
)

type cxResult struct {
	// Two bits for each answer. Bit 0 is the unmodified readout. Bit 1
	// is the same state with the gate. No gold name is provided to either.
	Exact, Name, First, Listed int
	// Teacher-forced diagnostics after the free generation is complete.
	Position [2]int
	Focus    [2]float64
	Borrow   [3]float64
}

type cxText struct {
	Bits, Borrow, FreeBorrow       float64
	Correct, Event, Dup4, Distinct int
}

type cxReport struct {
	Source, Weight, Input, Gate string
	Answer                      [][4]cxResult
	Prose                       [][2]cxText
}

func cxProbability(x pixelChoice) bool {
	sum, attn := 0., 0.
	for _, v := range x.mixed {
		if !(v >= 0 && v <= 1.00000001) {
			return false
		}
		sum += v
	}
	for _, v := range x.attention {
		attn += float64(v)
	}
	return x.borrowed >= 0 && x.borrowed <= x.gate && x.gate <= 1 && math.Abs(sum-1) < 1e-9 && math.Abs(attn-1) < 1e-5
}

// The two continuations never share a writable cache, and stop only at
// a period or the predeclared three-character ceiling.
func cxFree(d *pixelDecoder, x pixelChoice, history []symbol, coef []float64, copying bool) (string, float64) {
	w := namesFork(d)
	seq := slices.Clone(history)
	var out []rune
	b := 0.
	for range 3 {
		id := namesTop(x.logits[256:]) + 256
		if copying {
			id = x.best()
			b += x.borrowed
		}
		out = append(out, w.c.letters[id-256])
		if id == w.c.ids['。'] || len(out) == 3 {
			break
		}
		z := symbol{id, -1, -1, -1}
		if copying {
			x = w.copyStep(z, seq, coef, 256)
		} else {
			x = pixelChoice{logits: namesLogits(w, z)}
		}
		seq = append(seq, z)
	}
	return string(out), b
}

func cxScore(m *model, c pixelCodec, h crGroup, coef []float64) ([4]cxResult, [4][2]string) {
	var result [4]cxResult
	var replies [4][2]string
	for i := 0; i < 4; i += 2 {
		prefix := strings.TrimSuffix(h.prompt(i), h.Ask[0])
		shared := c.encode(prefix)
		origin := decoder(m, c)
		for _, z := range shared {
			origin.push(z)
		}
		for j, ask := range h.Ask {
			k := i + j
			if prefix+ask != h.prompt(k) {
				panic("prefix mismatch")
			}
			d := namesFork(origin)
			seq := append(slices.Clip(shared), c.encode(ask)...)
			last := len(seq) - 1
			for _, z := range seq[len(shared):last] {
				d.push(z)
			}
			x := d.copyStep(seq[last], seq[:last], coef, 256)
			for a := range 2 {
				replies[k][a], _ = cxFree(d, x, seq, coef, a == 1)
			}
			// Only this branch knows the correct identity.
			name := h.answer(k)
			r := &result[k]
			for a, answer := range replies[k] {
				ok := crAnswerFor(name, h.foil(k), answer, 0, 0)
				r.Exact |= qBool(ok.Exact) << a
				r.Name |= qBool(ok.Name) << a
				r.Listed |= qBool(ok.Listed) << a
				r.First |= qBool(ok.First) << a
			}
			for b, z := range c.encode(name) {
				head := apSelect(x.attention, 1+apPosition(h, k)+b)
				r.Position[b] = head.Correct
				r.Focus[b] = head.Probability
				r.Borrow[b] = x.borrowed
				x = d.copyStep(z, seq, coef, 256)
				seq = append(seq, z)
			}
			r.Borrow[2] = x.borrowed
		}
	}
	return result, replies
}

func cxTextScore(m *model, c pixelCodec, seq []symbol, coef []float64) ([2]cxText, [2]string) {
	var z [2]cxText
	var replies [2]string
	d := decoder(m, c)
	for j, s := range seq[:pgLength] {
		x := d.copyStep(s, seq[:j], coef, 0)
		id := seq[j+1][0]
		z[0].Correct += qBool(namesTop(x.logits) == id)
		z[0].Bits += namesLoss(x.logits, id)
		z[1].Correct += qBool(x.best() == id)
		z[1].Bits -= math.Log2(x.mixed[id])
		z[1].Borrow += x.borrowed
	}
	// Rebuild from only the first sixteen characters. This branch never
	// receives the true continuation.
	opening := seq[:16:16]
	initial := decoder(m, c)
	for _, s := range opening[:15] {
		initial.push(s)
	}
	for arm := range 2 {
		w := namesFork(initial)
		v := slices.Clone(opening)
		for range 48 {
			j := len(v) - 1
			id := 0
			if arm == 0 {
				id = 256 + namesTop(namesLogits(w, v[j])[256:])
			} else {
				x := w.copyStep(v[j], v[:j], coef, 256)
				id = x.best()
				z[1].FreeBorrow += x.borrowed
			}
			v = append(v, symbol{id, -1, -1, -1})
		}
		line := pgText(c, v[len(opening):])
		a := []rune(line)
		z[arm].Dup4 = pgDuplicates(a, 4)
		z[arm].Event = qBool(onFirst(a).Period != 0)
		z[arm].Distinct = len(a) - pgDuplicates(a, 1)
		replies[arm] = line
	}
	return z, replies
}

func cxLoadEval(t *testing.T, path, arm string, seed int) cxReport {
	key := pgName(arm, seed)
	var r cxReport
	pgJSON(path+key+"-eval.json", &r)
	f := cxFitRead(t, path, arm, seed)
	if r.Source != key || r.Weight != f.Weight || r.Gate != f.Gate || r.Input != cxManifest || len(r.Prose) != 256 || len(r.Answer) != 960 {
		t.Fatal("test identity", key)
	}
	for i, row := range r.Answer {
		for _, a := range row {
			if a.Exact < 0 || a.Exact&^a.Name != 0 || a.Name&^a.First != 0 || a.Name&^a.Listed != 0 || a.First < 0 || a.Listed < 0 || a.First > 3 || a.Listed > 3 {
				t.Fatal("answers", i)
			}
			for j, p := range a.Focus {
				if !(p >= 0 && p <= 1) || a.Position[j] < 0 || a.Position[j] > 1 || p > .5 && a.Position[j] != 1 {
					t.Fatal("attention", i)
				}
			}
			for _, p := range a.Borrow {
				if !(p >= 0 && p <= 1) {
					t.Fatal("gate", i)
				}
			}
		}
	}
	for i, row := range r.Prose {
		for j, a := range row {
			if !finite(a.Bits+a.Borrow+a.FreeBorrow) || a.Bits < 0 || a.Correct < 0 || a.Correct > 64 || a.Dup4 < 0 || a.Dup4 > 44 || a.Distinct < 1 || a.Distinct > 48 || a.Event < 0 || a.Event > 1 || a.Borrow < 0 || a.Borrow > 64 || a.FreeBorrow < 0 || a.FreeBorrow > 48 || j == 0 && a.Borrow+a.FreeBorrow != 0 {
				t.Fatal("prose", i)
			}
		}
	}
	return r
}

func cxTrace(t *testing.T, m *model, c pixelCodec, coef []float64, groups []crGroup) {
	checked := 0
	for _, h := range groups {
		a, reply := cxScore(m, c, h, coef)
		ref, names, att := apScore(m, c, h)
		for j := range 4 {
			if reply[j][0] != names[j] || a[j].Exact&1 != qBool(ref[j].Exact) {
				t.Fatal("free generation", j)
			}
			for k, v := range att[j] {
				if v.Count == 0 {
					continue
				}
				if v.Correct != a[j].Position[k] || math.Abs(v.Probability-a[j].Focus[k]) > 1e-7 {
					t.Fatal("position", j, k)
				}
				checked++
			}
		}
	}
	// Both the vocabulary logits and all the cache updates must be
	// unchanged. Include an out-of-alphabet character as a byte fallback.
	seq := c.encode(groups[0].prompt(0) + "☃その時、その時、")
	a, b := decoder(m, c), decoder(m, c)
	for i, z := range seq {
		x := a.copyStep(z, seq[:i], coef, 256)
		if !cxProbability(x) || !slices.Equal(x.logits, namesLogits(b, z)) {
			t.Fatal("distribution", i)
		}
		if i == 0 && x.borrowed != 0 {
			t.Fatal("boundary")
		}
	}
	fmt.Printf("parity scenes=%d positions=%d steps=%d\n", len(groups), checked, len(seq))
}

func TestRecombinationTrace(t *testing.T) {
	if os.Getenv("CX_TRACE") != "1" {
		t.Skip("CX_TRACE=1")
	}
	t.Chdir("../..")
	cxInputs(t)
	m, c, _ := cxModel(t, "Point", 42)
	var coef [97]float64
	for i := range coef {
		coef[i] = .011 * float64(i%11-5)
	}
	var groups []crGroup
	for i, h := range crMaterial("train") {
		if i%64 == 0 {
			groups = append(groups, h)
		}
	}
	cxTrace(t, m, c, coef[:], groups)
	for i, h := range groups[:4] {
		pool := [][]symbol{c.encode(strings.Repeat(h.prompt(i), 5))[:65]}
		f := cxFeatures(m, c, []crGroup{h}, pool)
		n := 0
		rows, ctx := crQuestions(c, h)
		for j, q := range rows {
			d := decoder(m, c)
			for k, z := range q[:len(q)-1] {
				x := d.push(z)
				if k+1 < ctx[j] {
					continue
				}
				if !slices.Equal(f[n].h, x.x) || f[n].role != 1+qBool(k+2 == len(q)) {
					t.Fatal("gate labels", n)
				}
				n++
			}
		}
		d := decoder(m, c)
		for _, z := range pool[0][:64] {
			if !slices.Equal(f[n].h, d.push(z).x) || f[n].role != 0 {
				t.Fatal("prose labels", n)
			}
			n++
		}
		if n != len(f) {
			t.Fatal("sample count")
		}
	}
}

func cxAssess(t *testing.T, arm string, seed int) {
	g, f := cxGetGate(t, arm, seed)
	m, c, weight := cxModel(t, arm, seed)
	key := pgName(arm, seed)
	prefix := cxRoot + key
	if _, e := os.Stat(prefix + "-eval.json"); e == nil {
		v := cxLoadEval(t, cxRoot, arm, seed)
		if v.Weight != weight {
			t.Fatal(key)
		}
		fmt.Println("checked", key)
		return
	} else if !os.IsNotExist(e) {
		t.Fatal(e)
	}
	start := time.Now()
	groups := cxGroups()
	cxTrace(t, m, c, g.Coefficients, crMaterial("train")[:2])
	v := cxReport{key, weight, cxManifest, f.Gate, make([][4]cxResult, len(groups)), make([][2]cxText, 256)}
	replies := make([][4][2]string, len(groups))
	pgParallel(len(groups), func(i int) { v.Answer[i], replies[i] = cxScore(m, c, groups[i], g.Coefficients) })
	var raw strings.Builder
	w := csv.NewWriter(&raw)
	mustWiki(w.Write([]string{"kind", "topic", "unit", "row", "prompt", "expected", "vocab", "copy"}))
	for i, h := range groups {
		if i%96 == 0 {
			_, s := crScore(m, c, h)
			if s[0] != replies[i][0][0] {
				t.Fatal("baseline", i)
			}
			line, err := PixelCopyText(cxSourcePath(arm, seed), cxRoot+f.Name+"-gate.json", h.prompt(0), 3)
			mustWiki(err)
			x, _, found := strings.Cut(line, "。")
			if found {
				line = x + "。"
			}
			if line != replies[i][0][1] {
				t.Fatal("CLI", i)
			}
		}
		for j, answer := range replies[i] {
			mustWiki(w.Write([]string{h.Kind, h.Topic, fmt.Sprint(i), fmt.Sprint(j), h.prompt(j), h.answer(j) + namesStop, answer[0], answer[1]}))
		}
	}
	w.Flush()
	mustWiki(w.Error())
	mustWiki(os.WriteFile(prefix+"-answers-local.csv", []byte(raw.String()), 0600))
	for n, h := range groups {
		if n%96 != 0 {
			continue
		}
		var hits, all [2]int
		for _, row := range v.Answer[n : n+96] {
			both := 3
			for _, r := range row {
				hits[0] += r.Exact & 1
				hits[1] += r.Exact >> 1
				both &= r.Exact
			}
			all[0] += both & 1
			all[1] += both >> 1
		}
		fmt.Printf("%s %s %s exact=%v/384 all=%v/96\n", time.Now().Format(time.RFC3339), key, h.Kind, hits, all)
	}
	var text [][]symbol
	rnRead(cxRoot+"natural.jsonl", func(a namesExcerpt) { text = append(text, c.encode(a.Text)) })
	if len(text) != 256 {
		t.Fatal("size")
	}
	output := make([][2]string, len(text))
	pgParallel(len(text), func(i int) { v.Prose[i], output[i] = cxTextScore(m, c, text[i], g.Coefficients) })
	raw.Reset()
	w = csv.NewWriter(&raw)
	mustWiki(w.Write([]string{"source", "row", "opening", "vocab", "copy"}))
	var counts [2]int
	for i, seq := range text {
		prompt := pgText(c, seq[:16])
		if i%64 == 0 {
			prior := pgPredict(m, c, seq)
			bits, hits := 0., 0
			for j, x := range prior.B {
				bits += x
				hits += qBool(prior.OK[j])
			}
			if bits != v.Prose[i][0].Bits || hits != v.Prose[i][0].Correct {
				t.Fatal("teacher", i)
			}
			a, e := pixelChars(m, c, prompt, 48)
			mustWiki(e)
			b, e := PixelCopyText(cxSourcePath(arm, seed), cxRoot+f.Name+"-gate.json", prompt, 48)
			mustWiki(e)
			if a != output[i][0] || b != output[i][1] {
				t.Fatal("natural CLI", i)
			}
		}
		for j := range 2 {
			counts[j] += v.Prose[i][j].Event
		}
		mustWiki(w.Write([]string{pgDocs[i/128], fmt.Sprint(i % 128), prompt, output[i][0], output[i][1]}))
	}
	w.Flush()
	mustWiki(w.Error())
	mustWiki(os.WriteFile(prefix+"-local.csv", []byte(raw.String()), 0600))
	mustWiki(saveJSON(prefix+"-eval.json", v))
	cxLoadEval(t, cxRoot, arm, seed)
	fmt.Printf("%s %s natural events=%v/256 %.1fs\n", time.Now().Format(time.RFC3339), key, counts, time.Since(start).Seconds())
}

func TestRecombinationEval(t *testing.T) {
	key := os.Getenv("CX_EVAL")
	if key == "" {
		t.Skip("CX_EVAL=42,77,123")
	}
	t.Chdir("../..")
	cxInputs(t)
	for _, seed := range ulSeed(key) {
		for _, arm := range cxSelect() {
			cxAssess(t, arm, seed)
		}
	}
}
