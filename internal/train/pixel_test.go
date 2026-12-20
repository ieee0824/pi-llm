package train

import (
	"math"
	"math/rand/v2"
	"testing"
	"unicode/utf8"
)

func TestPixelCodec(t *testing.T) {
	for _, mode := range []string{"A", "B", "C", "D"} {
		c := codec(mode, "あ猫")
		for _, s := range []string{"a", "猫\x00", "猫a日\n英語🙂", "a\x00\x00\x00", "\u0080\u07ff\u0800\ud7ff\ue000\uffff\U00010000\U0010ffff"} {
			var got []byte
			for _, z := range c.encode(s) {
				got = append(got, c.bytes(z)...)
				if mode == "D" {
					if utfWidth(z[0]) != len(c.bytes(z)) {
						t.Fatal(z)
					}
					lo, hi := secondRange(z[0])
					if z[1] >= 0 && (z[1] < lo || z[1] >= hi) {
						t.Fatal(z)
					}
				}
			}
			if string(got) != s {
				t.Fatalf("%s: %q != %q", mode, got, s)
			}
		}
	}
	if bad, tail := invalidBytes([]byte{0xf0, 0x80, 0x61, 0xe3, 0x81}); bad != 2 || tail != 2 {
		t.Fatal(bad, tail)
	}
}

func TestPixelUTF8Limits(t *testing.T) {
	for id := 0; id < 179; id++ {
		lo, hi := secondRange(id)
		for k := 0; k < 64; k++ {
			z := symbol{id, k, 0, 0}
			for j := utfWidth(id); j < 4; j++ {
				z[j] = -1
			}
			if utf8.Valid(codec("D", "").bytes(z)) != (k >= lo && k < hi) {
				t.Fatal(id, k)
			}
		}
	}
}

func TestPixelIncremental(t *testing.T) {
	for _, mode := range []string{"A", "B", "C", "D"} {
		c := codec(mode, "猫")
		m := c.model(42, 16, 24)
		tr := &tape{eval: true}
		seq := c.encode("猫a🙂猫は庭にいる。")
		var x []vec
		for _, z := range seq {
			x = append(x, c.input(m, tr, z))
		}
		full := m.cyclic(tr, x, 0)
		d := decoder(m, c)
		for i, z := range seq {
			h := d.push(z)
			expected := tr.norm(m.final, full[i])
			for k, v := range h.x {
				if !(math.Abs(float64(v-expected.x[k])) < 1e-5) {
					t.Fatal(mode, i, k)
				}
			}
		}
		for _, s := range []string{"A", "ab", "猫A", "猫ab"} {
			b, _ := decoder(m, c).generate(s, 9, rand.New(rand.NewPCG(42, 1)))
			if len(b) < 9 || mode == "D" && !utf8.Valid(b) {
				t.Fatal(mode, s, b)
			}
		}
	}
}
