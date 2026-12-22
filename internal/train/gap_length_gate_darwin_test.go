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

func gdLabel(arm string, a int) string {
	if a == 0 {
		return arm
	}
	switch arm {
	case "Point", "Cross":
		return cxWith(arm)
	case "Narrow", "Wide":
		return arm + "Copy"
	}
	panic("arm")
}
func gdFitRecord(t *testing.T, path, arm string, seed int) cxFit {
	if arm == "Cross" || arm == "Point" {
		return cxFitRead(t, path, arm, seed)
	}
	name := pgName(gdLabel(arm, 1), seed)
	var r cxFit
	pgJSON(path+name+"-fit.json", &r)
	if r.Name != name || len(r.Gate) != 64 || len(r.Weight) != 64 || len(r.Order) != 64 || r.Input != gdManifest || r.Questions != crHash(gdOrder(seed, arm)[:512]) || r.Counts != [3]int{8192, 3584, 2048} || math.Abs(r.Before-math.Ln2) > 1e-10 || !(r.After >= 0 && r.After < r.Before) {
		t.Fatal("fit", name)
	}
	for j, n := range r.Counts {
		if r.Positive[j] < 0 || r.Positive[j] > n || !(r.Mean[j] >= 0 && r.Mean[j] <= 1) {
			t.Fatal("fit samples")
		}
	}
	return r
}
func gdFit(t *testing.T, arm string, seed int) (*model, pixelCodec, pixelGate, cxFit) {
	if arm == "Cross" {
		m, c, w := cxModel(t, arm, seed)
		g, f := cxGetGate(t, arm, seed)
		if w != f.Weight {
			t.Fatal("wrong baseline")
		}
		return m, c, g, f
	}
	ref := cxLoadRun(t, cxRoot, pgName("Cross", seed))
	progress := gdLoadRun(t, gdRoot, arm, ref)
	prefix := gdRoot + progress.Name
	m, c, e := loadPixel(prefix)
	mustWiki(e)
	if pgHash(t, prefix+".safetensors") != progress.Weight || m.count() != 999492 || m.d != 96 || m.query != queryValue || c.Alphabet != pgCodec(t).Alphabet || c.Mode != "A" || c.Loop != "W2" || m.shift != 0 {
		t.Fatal("wrong model")
	}
	name := pgName(gdLabel(arm, 1), seed)
	path := gdRoot + name
	train, _ := apBatches(pgRead(t, c, "train"), seed)
	plain := cxNatural(train)
	cfg := pgHash(t, prefix+".json")
	if _, e := os.Stat(path + "-fit.json"); os.IsNotExist(e) {
		start := time.Now()
		qs := gdOrder(seed, arm)[:512]
		f := cxFit{Name: name, Input: gdManifest, Weight: progress.Weight, Order: crHash(plain), Questions: crHash(qs)}
		coef := cxFitGate(cxFeatures(m, c, qs, plain), &f)
		g := pixelGate{pixelCopyFormat, progress.Weight, cfg, coef}
		mustWiki(saveJSON(path+"-gate.json", g))
		f.Gate = pgHash(t, path+"-gate.json")
		mustWiki(saveJSON(path+"-fit.json", f))
		fmt.Printf("%s %s positives=%v %.1fs\n", time.Now().Format(time.RFC3339), name, f.Positive, time.Since(start).Seconds())
	} else if e != nil {
		t.Fatal(e)
	}
	f := gdFitRecord(t, gdRoot, arm, seed)
	var g pixelGate
	pgJSON(path+"-gate.json", &g)
	if f.Gate != pgHash(t, path+"-gate.json") || f.Order != crHash(plain) || f.Weight != progress.Weight {
		t.Fatal("fit mismatch")
	}
	mustWiki(g.check(prefix))
	return m, c, g, f
}
func TestGapLengthEval(t *testing.T) {
	k := os.Getenv("GD_EVAL")
	if k == "" {
		t.Skip("GD_EVAL=42,77,123")
	}
	t.Chdir("../..")
	gdInputs(t)
	arms := gdArms
	if s := os.Getenv("GD_ARMS"); s != "" {
		arms = strings.Split(s, ",")
	}
	for _, seed := range ulSeed(k) {
		for _, arm := range arms {
			if !slices.Contains(gdArms, arm) {
				t.Fatal("arm")
			}
			m, c, g, f := gdFit(t, arm, seed)
			cxTrace(t, m, c, g.Coefficients, gdOrder(seed, arm)[:2])
			gdMeasure(t, arm, seed, m, c, g, f)
		}
	}
}
