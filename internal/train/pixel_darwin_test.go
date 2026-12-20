//go:build darwin && cgo && metal

package train

import "testing"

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
