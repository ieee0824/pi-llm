//go:build darwin && cgo && metal

package train

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPixelMetal(t *testing.T) {
	dev, err := newMetal(config{}, shape{})
	if err != nil {
		t.Fatal(err)
	}
	defer dev.close()
	for _, mode := range []string{"A", "B", "C", "D"} {
		t.Run(mode, func(t *testing.T) {
			c := codec(mode, "猫山")
			a, b := c.model(42, 16, 32), c.model(42, 16, 32)
			batch := [][]symbol{c.encode("猫A\x00é山😀。"), c.encode("山\u0800\ud7ff\U00010000\U0010ffff"), c.encode("猫a")}
			var ref metrics
			for _, seq := range batch {
				r := c.reference(a, seq)
				ref.loss += r.loss
				ref.n += r.n
			}
			got, err := dev.(*metalDevice).pixelBatch(b, c, batch, true)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range []*model{a, b} {
				if err := newOptimizer(m).update(ref.n, 0, .0001, true); err != nil {
					t.Fatal(err)
				}
			}
			l, g, w := compareMetal(t, a, b, ref, got)
			t.Log(l, g, w)
		})
	}
}

func TestPixelCharacterScoring(t *testing.T) {
	dev, err := newMetal(config{}, shape{})
	if err != nil {
		t.Fatal(err)
	}
	defer dev.close()
	for _, mode := range []string{"A", "C", "D"} {
		c := codec(mode, "猫")
		m := c.model(42, 16, 24)
		windows := []string{"猫a犬😀山", "山猫\x00", "日本語", "青い空", "猫はどこ"}
		a, err := dev.(*metalDevice).assess(m, c, windows)
		if err != nil {
			t.Fatal(err)
		}
		var total, correct, chars int
		var loss float64
		for _, s := range windows {
			seq := c.encode(s)
			loss += c.reference(m, seq).loss
			if n := len(c.encode(s[:3])); n > 1 {
				loss -= c.reference(m, seq[:n]).loss
			}
			total += len(s) - 3
			for i, r := range s {
				if i == 0 {
					continue
				}
				want := string(r)
				b, _ := decoder(m, c).generate(s[:i], len(want), nil)
				if string(b[:len(want)]) == want {
					correct++
				}
				chars++
			}
		}
		if a.Correct != correct || a.Characters != chars || a.Bytes != total || math.Abs(a.BPB-loss/math.Ln2/float64(total)) > 1e-5 {
			t.Fatal(mode, a, correct, chars, loss)
		}
	}
}

func TestCoolingStart(t *testing.T) {
	dir := t.TempDir()
	c := codec("A", "山水")
	m := c.model(42, 16, 24)
	path := filepath.Join(dir, "A-42")
	if err := m.export(path + ".safetensors"); err != nil {
		t.Fatal(err)
	}
	if err := saveJSON(path+".json", c); err != nil {
		t.Fatal(err)
	}
	data := fmt.Sprintf("mode,seed,steps,params\nA,42,3072,%d\n", m.count())
	if err := os.WriteFile(filepath.Join(dir, "training.csv"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	loaded := c.model(43, 16, 24)
	steps, err := loadCoolingStart(loaded, c, 42, dir)
	if err != nil || steps != 3072 {
		t.Fatal(steps, err)
	}
	for name, w := range m.w {
		if !slices.Equal(w.x, loaded.w[name].x) {
			t.Fatal(name)
		}
	}
	if _, err := loadCoolingStart(loaded, codec("A", "水山"), 42, dir); err == nil {
		t.Fatal("accepted different alphabet")
	}
	if _, err := loadCoolingStart(loaded, c, 43, dir); err == nil {
		t.Fatal("accepted missing seed")
	}
}
