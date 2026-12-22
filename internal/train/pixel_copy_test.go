package train

import (
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestPixelMix(t *testing.T) {
	scores := make([]float32, 259)
	scores[0] = 100 // excluded in character generation
	past := []symbol{{257}, {8}, {257}, {256}}
	p := []float32{.125, .25, .125, .125, .375}
	for _, g := range []float64{0, .375, 1} {
		x := mixPixel(scores, p, past, g, 256)
		base := (1 - g*.75) / 3
		if x.borrowed != g*.75 || x.mixed[0] != 0 || x.mixed[256] != base+g*.375 || x.mixed[257] != base+g*.375 || x.mixed[258] != base || x.best() != 256 {
			t.Fatalf("gate %.3f %v", g, x.mixed[256:])
		}
		y := mixPixel(scores, p, past, g, 0)
		if math.Abs(y.mixed[0]-(1-.75*g)) > 1e-12 || !(y.mixed[8] < 1e-40) {
			t.Fatal("byte fallback")
		}
	}
	if gateValue([]float64{.5, -.25, -.5}, []float32{2, 2}) != .5 {
		t.Fatal("bias")
	}
}

func TestPixelCopyParity(t *testing.T) {
	c := codec("A", "空と雪。A")
	c.Loop = "W2"
	m := c.model(4502, 96, 0)
	a, b := decoder(m, c), decoder(m, c)
	seq := c.encode("空と雪。雪と雪☃Aと空。")
	w := make([]float64, 97)
	w[96] = -1000 // sigmoid rounds exactly to zero
	for i, z := range seq {
		x := a.copyStep(z, seq[:i], w, 256)
		h := b.push(z)
		want := (&tape{eval: true}).linear(m.emb, h).x
		if !slices.Equal(want, x.logits) || x.gate != 0 || x.best() != 256+slices.Index(want[256:], slices.Max(want[256:])) {
			t.Fatal("prefix", i)
		}
		if len(x.attention) != i+1 {
			t.Fatal(i)
		}
		total := 0.
		for _, p := range x.mixed {
			total += p
		}
		if math.Abs(total-1) > 1e-9 {
			t.Fatal("sum", i, total)
		}
	}
}

func TestPixelCopyFile(t *testing.T) {
	path := t.TempDir() + "/copy"
	c := codec("A", "空と雪。A")
	c.Loop = "W2"
	m := c.model(4502, 96, 0)
	if e := m.export(path + ".safetensors"); e != nil {
		t.Fatal(e)
	}
	if e := saveJSON(path+".json", c); e != nil {
		t.Fatal(e)
	}
	hash := func(p string) string {
		b, e := os.ReadFile(path + p)
		if e != nil {
			t.Fatal(e)
		}
		return fmt.Sprintf("%x", sha256.Sum256(b))
	}
	g := pixelGate{pixelCopyFormat, hash(".safetensors"), hash(".json"), make([]float64, 97)}
	gateFile := path + "-gate.json"
	put := func() {
		if e := saveJSON(gateFile, g); e != nil {
			t.Fatal(e)
		}
	}
	g.Coefficients[96] = -1000
	put()
	prompt := "空と雲☃と雪"
	line, e := PixelCopyText(path, gateFile, prompt, 8)
	if e != nil || utf8.RuneCountInString(line) != 8 || strings.Trim(line, c.Alphabet) != "" {
		t.Fatal(line, e)
	}
	old, e := PixelText(path, prompt, 8)
	if e != nil || line != old {
		t.Fatal("gate disabled", line, old, e)
	}
	g.Coefficients[96] = 1000
	put()
	if line, e = PixelCopyText(path, gateFile, "空雪", 1); e != nil || utf8.RuneCountInString(line) != 1 {
		t.Fatal(e, line)
	}
	g.Metadata = "wrong"
	put()
	if _, e = PixelCopyText(path, gateFile, prompt, 1); e == nil {
		t.Fatal("accepted wrong metadata")
	}
	g.Metadata = hash(".json")
	g.Weight = "wrong"
	put()
	if _, e = PixelCopyText(path, gateFile, prompt, 1); e == nil {
		t.Fatal("accepted wrong weights")
	}
	g.Weight = hash(".safetensors")
	g.Coefficients = g.Coefficients[:96]
	put()
	if _, e = PixelCopyText(path, gateFile, prompt, 1); e == nil {
		t.Fatal("accepted wrong size")
	}
}
