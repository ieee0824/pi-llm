//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"math"
	"os"
	"slices"
	"testing"
	"time"
)

func stFitData(m *model, c pixelCodec, scenes []stScene, plain [][]symbol) []cxFeature {
	parts := make([][]cxFeature, len(scenes)+len(plain))
	pgParallel(len(parts), func(i int) {
		if i >= len(scenes) {
			d := decoder(m, c)
			for _, s := range plain[i-len(scenes)][:64] {
				parts[i] = append(parts[i], cxFeature{d.push(s).x, 0})
			}
			return
		}
		h := scenes[i]
		for k := range 4 {
			d := decoder(m, c)
			sites := h.positions(k)
			prompt := c.encode(h.prompt(k))
			all := append(prompt, c.encode(h.answer(k))...)
			for j, s := range all[:len(all)-1] {
				v := d.push(s)
				if j+1 >= len(prompt) {
					_, copy := sites[j+1-len(prompt)]
					parts[i] = append(parts[i], cxFeature{v.x, 2 - qBool(copy)})
				}
			}
		}
	})
	return slices.Concat(parts...)
}

func stModel(t *testing.T, arm string, seed int) (*model, pixelCodec, string) {
	if arm == "New" {
		return mpModel(t, arm, seed)
	}
	if arm == "Relay" {
		arm = "Locate"
	}
	key := pgName(arm, seed)
	r := stReadRun(t, stRoot, arm, seed)
	m, c, e := loadPixel(stRoot + key)
	mustWiki(e)
	if r.Weight != pgHash(t, stRoot+key+".safetensors") || m.count() != 999492 || m.shift != 0 || m.query != queryValue || c.Loop != "W2" || c.Mode != "A" || c.Alphabet != pgCodec(t).Alphabet {
		t.Fatal("model", key)
	}
	return m, c, r.Weight
}

func stFitRead(t *testing.T, path string, seed int) cxFit {
	var r cxFit
	name := pgName("Relay", seed)
	pgJSON(path+name+"-fit.json", &r)
	if r.Name != name || r.Input != stManifest || r.Counts != [3]int{8192, 3584, 9216} || r.Questions != crHash(stOrder(seed)[:128]) || len(r.Weight) != 64 || len(r.Order) != 64 || len(r.Gate) != 64 || math.Abs(r.Before-math.Ln2) > 1e-10 || !finite(r.Before+r.After) || r.After < 0 || r.After >= r.Before {
		t.Fatal("gate", name)
	}
	for j, n := range r.Counts {
		if r.Positive[j] < 0 || r.Positive[j] > n || !(r.Mean[j] >= 0 && r.Mean[j] <= 1) {
			t.Fatal("fit count")
		}
	}
	return r
}

func stReadGate(t *testing.T, seed int) (pixelGate, cxFit) {
	r := stFitRead(t, stRoot, seed)
	var g pixelGate
	path := stRoot + r.Name + "-gate.json"
	pgJSON(path, &g)
	if pgHash(t, path) != r.Gate || r.Weight != g.Weight {
		t.Fatal("gate identity")
	}
	mustWiki(g.check(stRoot + pgName("Locate", seed)))
	return g, r
}

func TestReturnStoryGate(t *testing.T) {
	key := os.Getenv("ST_GATE")
	if key == "" {
		t.Skip("ST_GATE=42,77,123")
	}
	t.Chdir("../..")
	stInputs(t)
	pool := mpRead(t, pgCodec(t), "New")
	for _, seed := range ulSeed(key) {
		start := time.Now()
		m, c, w := stModel(t, "Locate", seed)
		normal, _ := stBatches(pool, seed)
		text := cxNatural(normal)
		scenes := stOrder(seed)[:128]
		name := pgName("Relay", seed)
		prefix := stRoot + name
		if _, e := os.Stat(prefix + "-fit.json"); os.IsNotExist(e) {
			r := cxFit{Name: name, Input: stManifest, Weight: w, Order: crHash(text), Questions: crHash(scenes)}
			rows := stFitData(m, c, scenes, text)
			coef := cxFitGate(rows, &r)
			gate := pixelGate{pixelCopyFormat, w, pgHash(t, stRoot+pgName("Locate", seed)+".json"), coef}
			mustWiki(saveJSON(prefix+"-gate.json", gate))
			r.Gate = pgHash(t, prefix+"-gate.json")
			mustWiki(saveJSON(prefix+"-fit.json", r))
		} else if e != nil {
			t.Fatal(e)
		}
		_, r := stReadGate(t, seed)
		if r.Weight != w || r.Order != crHash(text) {
			t.Fatal("gate data")
		}
		fmt.Printf("%s %s labels=%v positives=%v loss=%.8f->%.8f %.1fs\n", time.Now().Format(time.RFC3339), name, r.Counts, r.Positive, r.Before, r.After, time.Since(start).Seconds())
	}
}
