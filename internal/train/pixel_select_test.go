package train

import (
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWeightedRecallText(t *testing.T) {
	c := codec("A", "山空。")
	c.Loop = "W2"
	path := filepath.Join(t.TempDir(), "tiny")
	file := path + "-weights.json"
	if err := c.model(54, 96, 0).export(path + ".safetensors"); err != nil {
		t.Fatal(err)
	}
	save := func(file string, v any) {
		t.Helper()
		if err := saveJSON(file, v); err != nil {
			t.Fatal(err)
		}
	}
	save(path+".json", c)
	hash := func(suffix string) string {
		t.Helper()
		data, err := os.ReadFile(path + suffix)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%x", sha256.Sum256(data))
	}
	// A constant sigmoid with output 0.25 must implement fixed recall.
	var zero float64
	cfg := recallConfig{recallFormat, hash(".safetensors"), hash(".json"), []*float64{&zero, &zero, &zero, &zero, &zero, &zero, &zero}}
	save(file, cfg)
	for _, p := range []string{"山", "☃☃", "山☃", "山空空。", strings.Repeat("山", 42) + "。"} {
		want, err := PixelRecallText(path, p, 8, .25, 12)
		if err != nil {
			t.Fatal(err)
		}
		got, err := PixelWeightedRecallText(path, file, p, 8)
		if err != nil || got != want {
			t.Fatalf("fixed recall with %q: got %q, want %q, err %v", p, got, want, err)
		}
	}
	for _, p := range []string{"", string([]byte{0xff})} {
		if _, err := PixelWeightedRecallText(path, file, p, 4); err == nil {
			t.Fatal("invalid prompt")
		}
	}
	if _, err := PixelWeightedRecallText(path, file, "山", 0); err == nil {
		t.Fatal("zero count")
	}
	reject := func(bad recallConfig) {
		t.Helper()
		save(file, bad)
		if _, err := PixelWeightedRecallText(path, file, "山空", 1); err == nil {
			t.Fatal("accepted invalid recall weights", bad)
		}
	}
	bad := cfg
	bad.Coefficients = cfg.Coefficients[:6]
	reject(bad)
	bad.Coefficients = append(cfg.Coefficients, &zero)
	reject(bad)
	bad.Coefficients = append(cfg.Coefficients[:6:6], nil)
	reject(bad)
	bad = cfg
	bad.Format = pixelCopyFormat
	reject(bad)
	bad = cfg
	bad.Weight = cfg.Metadata
	reject(bad)
	bad = cfg
	bad.Metadata = cfg.Weight
	reject(bad)
}

func TestRecallMixture(t *testing.T) {
	w := recallWeights{0, 1, -1}
	if w.amount(recallFeatures{}) != .25 || math.Abs(w.amount(recallFeatures{math.Log(3)})-.375) > 1e-12 {
		t.Fatal("mixture range")
	}
	p := recallPair{p: []float64{.6, .4}, q: []float64{0, 1}}
	if p.best(w.amount(recallFeatures{0, 4})) != 0 || p.best(w.amount(recallFeatures{4, 0})) != 1 {
		t.Fatal("feature-dependent choice")
	}
}
