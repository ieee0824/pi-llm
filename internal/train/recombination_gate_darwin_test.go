//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

var cxSources = []string{"Point", "Cross"}
var cxArms = []string{"Point", "Copy", "Cross", "Both"}

func cxWith(arm string) string {
	switch arm {
	case "Point":
		return "Copy"
	case "Cross":
		return "Both"
	}
	panic(arm)
}

func cxSelect() []string {
	key := os.Getenv("CX_SOURCE")
	if key == "" {
		return cxSources
	}
	if !slices.Contains(cxSources, key) {
		panic("CX_SOURCE=Point or Cross")
	}
	return []string{key}
}

func cxSourcePath(arm string, seed int) string {
	switch arm {
	case "Point":
		return apRoot + pgName(arm, seed)
	case "Cross":
		return cxRoot + pgName(arm, seed)
	}
	panic(arm)
}

func cxModel(t *testing.T, arm string, seed int) (*model, pixelCodec, string) {
	if arm == "Point" {
		return apModel(t, arm, seed)
	}
	name := pgName(arm, seed)
	p := cxLoadRun(t, cxRoot, name)
	cxPairRuns(t, apLoadRun(t, apRoot, pgName("Point", seed)), p)
	m, c, e := loadPixel(cxRoot + name)
	mustWiki(e)
	if m.count() != p.Params || m.d != 96 || m.shift != 0 || m.query != queryValue || c.Alphabet != pgCodec(t).Alphabet || c.Loop != "W2" || pgHash(t, cxRoot+name+".safetensors") != p.Weight {
		t.Fatal("new model")
	}
	return m, c, p.Weight
}

type cxFeature struct {
	h    []float32
	role int
}
type cxFit struct {
	Name, Input, Weight, Order, Questions, Gate string
	Counts, Positive                            [3]int
	Mean                                        [3]float64
	Before, After                               float64
}

// The label denotes the kind of token to be generated, never a
// particular character or an index in the history. Pick equal numbers
// of text examples from the start of each of the two training streams.
func cxNatural(train [][][]symbol) [][]symbol {
	a := make([][]symbol, 128)
	for j := 0; j < 64; j++ {
		for k := range 2 {
			a[64*k+j] = train[j/3][3*k+j%3]
		}
	}
	return a
}

func cxFeatures(m *model, c pixelCodec, groups []crGroup, text [][]symbol) []cxFeature {
	chunks := make([][]cxFeature, len(groups)+len(text))
	pgParallel(len(chunks), func(i int) {
		if i >= len(groups) {
			d := decoder(m, c)
			for _, z := range text[i-len(groups)][:pgLength] {
				chunks[i] = append(chunks[i], cxFeature{d.push(z).x, 0})
			}
			return
		}
		h := groups[i]
		for j := 0; j < 4; j += 2 {
			prefix := strings.TrimSuffix(h.prompt(j), h.Ask[0])
			d := decoder(m, c)
			for _, z := range c.encode(prefix) {
				d.push(z)
			}
			for n, q := range h.Ask {
				w := namesFork(d)
				if prefix+q != h.prompt(j+n) {
					panic("prompt split")
				}
				ask := c.encode(q)
				for _, z := range ask[:len(ask)-1] {
					w.push(z)
				}
				prev := ask[len(ask)-1]
				// Predict each answer character from only its preceding tokens.
				for _, z := range c.encode(h.answer(j + n)) {
					chunks[i] = append(chunks[i], cxFeature{w.push(prev).x, 1})
					prev = z
				}
				chunks[i] = append(chunks[i], cxFeature{w.push(prev).x, 2}) // stop
			}
		}
	})
	return slices.Concat(chunks...)
}

// Full batch binary cross entropy and a quadratic penalty on slopes.
// role 0 is ordinary prose, 1 is the name, and 2 is the closing stop.
func cxGradient(coef []float64, rows []cxFeature) (float64, []float64) {
	grad := make([]float64, len(coef))
	bias := len(coef) - 1
	loss := 0.
	for _, v := range rows {
		if len(v.h) != bias {
			panic("gate width")
		}
		p := gateValue(coef, v.h)
		a := p
		if v.role == 1 {
			loss -= math.Log(p)
			a--
		} else {
			loss -= math.Log1p(-p)
		}
		for i, x := range v.h {
			grad[i] += a * float64(x)
		}
		grad[bias] += a
	}
	scale := 1 / float64(len(rows))
	loss *= scale
	for i := range grad {
		grad[i] *= scale
		if i != bias {
			loss += .0005 * coef[i] * coef[i]
			grad[i] += .001 * coef[i]
		}
	}
	return loss, grad
}
func cxFitGate(rows []cxFeature, r *cxFit) []float64 {
	coef, v, s := make([]float64, 97), make([]float64, 97), make([]float64, 97)
	for step := 1; step <= 128; step++ {
		loss, d := cxGradient(coef, rows)
		if step == 1 {
			r.Before = loss
		}
		if !finite(loss) {
			panic("gate diverged")
		}
		a, b := 1-math.Pow(.9, float64(step)), 1-math.Pow(.999, float64(step))
		for j, g := range d {
			v[j] = .9*v[j] + .1*g
			s[j] = .999*s[j] + .001*g*g
			coef[j] -= .02 * (v[j] / a) / (math.Sqrt(s[j]/b) + 1e-8)
		}
	}
	r.After, _ = cxGradient(coef, rows)
	for _, v := range rows {
		p := gateValue(coef, v.h)
		r.Counts[v.role]++
		r.Mean[v.role] += p
		r.Positive[v.role] += qBool(p >= .5)
	}
	for j := range 3 {
		r.Mean[j] /= float64(r.Counts[j])
	}
	return coef
}

func cxFitRead(t *testing.T, path, arm string, seed int) cxFit {
	key := pgName(cxWith(arm), seed)
	var r cxFit
	pgJSON(path+key+"-fit.json", &r)
	rows := apOrder(seed)
	if arm == "Cross" {
		rows = cxOrder(seed)
	}
	if r.Name != key || r.Counts != [3]int{8192, 3584, 2048} || len(r.Weight) != 64 || len(r.Gate) != 64 || len(r.Order) != 64 || r.Input != cxManifest || r.Questions != crHash(rows[:512]) || math.Abs(r.Before-math.Ln2) > 1e-10 || !(r.After >= 0 && r.After < r.Before) {
		t.Fatal("fit", key)
	}
	for j, n := range r.Counts {
		if r.Positive[j] < 0 || r.Positive[j] > n || !(r.Mean[j] >= 0 && r.Mean[j] <= 1) {
			t.Fatal("fit labels", j)
		}
	}
	return r
}
func cxGetGate(t *testing.T, arm string, seed int) (pixelGate, cxFit) {
	r := cxFitRead(t, cxRoot, arm, seed)
	file := cxRoot + r.Name + "-gate.json"
	var g pixelGate
	pgJSON(file, &g)
	if r.Gate != pgHash(t, file) || r.Weight != g.Weight {
		t.Fatal("gate source")
	}
	mustWiki(g.check(cxSourcePath(arm, seed)))
	return g, r
}
func TestRecombinationGate(t *testing.T) {
	key := os.Getenv("CX_GATE")
	if key == "" {
		t.Skip("CX_GATE=42,77,123")
	}
	t.Chdir("../..")
	cxInputs(t)
	pool := pgRead(t, pgCodec(t), "train")
	for _, seed := range ulSeed(key) {
		train, _ := apBatches(pool, seed)
		text := cxNatural(train)
		for _, arm := range cxSelect() {
			start := time.Now()
			m, c, weight := cxModel(t, arm, seed)
			if m.d != 96 || m.shift != 0 || m.count() != 999492 {
				t.Fatal("model")
			}
			groups := apOrder(seed)
			if arm == "Cross" {
				groups = cxOrder(seed)
			}
			groups = groups[:512]
			name := pgName(cxWith(arm), seed)
			path := cxRoot + name
			if _, e := os.Stat(path + "-fit.json"); os.IsNotExist(e) {
				r := cxFit{Name: name, Input: cxManifest, Weight: weight, Order: crHash(text), Questions: crHash(groups)}
				v := cxFeatures(m, c, groups, text)
				a := cxFitGate(v, &r)
				g := pixelGate{pixelCopyFormat, weight, pgHash(t, cxSourcePath(arm, seed)+".json"), a}
				mustWiki(saveJSON(path+"-gate.json", g))
				r.Gate = pgHash(t, path+"-gate.json")
				mustWiki(saveJSON(path+"-fit.json", r))
			} else if e != nil {
				t.Fatal(e)
			}
			_, r := cxGetGate(t, arm, seed)
			if r.Weight != weight || r.Order != crHash(text) {
				t.Fatal("source")
			}
			fmt.Printf("%s %s %v active=%v loss=%.8f->%.8f %.1fs\n", time.Now().Format(time.RFC3339), name, r.Counts, r.Positive, r.Before, r.After, time.Since(start).Seconds())
		}
	}
}

func TestRecombinationGradient(t *testing.T) {
	rows := []cxFeature{{[]float32{1, 2, -.5}, 0}, {[]float32{-2, 1, .125}, 2}, {[]float32{.25, 1, 2}, 1}}
	x := []float64{.4, -.35, .19, -.11}
	_, g := cxGradient(x, rows)
	for j, s := range x {
		x[j] = s + 1e-6
		a, _ := cxGradient(x, rows)
		x[j] = s - 1e-6
		b, _ := cxGradient(x, rows)
		x[j] = s
		if math.Abs((a-b)/2e-6-g[j]) > 1e-8 {
			t.Fatal("central difference", j, g[j], (a-b)/2e-6)
		}
	}
}
