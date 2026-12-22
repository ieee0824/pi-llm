package train

import (
	"path/filepath"
	"testing"
	"unicode/utf8"
)

func TestPixelText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "char")
	c := codec("A", "空と雪。A")
	c.Loop = "W2"
	m := c.model(9003, 96, 0)
	if e := m.export(path + ".safetensors"); e != nil {
		t.Fatal(e)
	}
	if e := saveJSON(path+".json", c); e != nil {
		t.Fatal(e)
	}
	prompt := "雪と雲☃"
	line, e := PixelText(path, prompt, 9)
	if e != nil || !utf8.ValidString(line) || utf8.RuneCountInString(line) != 9 {
		t.Fatal(line, e)
	}
	for k, r := range []rune(line) {
		if _, ok := c.ids[r]; !ok {
			t.Fatal("byte output", r)
		}
		// Recompute from the full, independently encoded context on every step.
		d := decoder(m, c)
		var h vec
		for _, x := range c.encode(prompt + string([]rune(line)[:k])) {
			h = d.push(x)
		}
		tr := &tape{eval: true}
		scores := c.logits(m, tr, h, absent, 0).x
		best := 256
		for j := 257; j < len(scores); j++ {
			if scores[j] > scores[best] {
				best = j
			}
		}
		if r != c.letters[best-256] {
			t.Fatalf("step %d differed", k)
		}
	}
	short, e := PixelText(path, prompt, 1)
	if e != nil || short != string([]rune(line)[0]) {
		t.Fatal(short, e)
	}
	for _, q := range []struct {
		p string
		n int
	}{{"空", 0}, {"空", -2}, {"", 1}, {string([]byte{255}), 3}} {
		if _, e := PixelText(path, q.p, q.n); e == nil {
			t.Fatal("invalid input", q)
		}
	}
}

func TestPixelTextUsesCharactersOnly(t *testing.T) {
	c := codec("A", "雪あ")
	m := c.model(1, 16, 16)
	clear(m.emb.x)
	out, e := pixelChars(m, c, "あ", 4)
	if e != nil || out != "雪雪雪雪" {
		t.Fatal(out, e)
	}
}
