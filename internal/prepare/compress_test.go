package prepare

import (
	"bytes"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

func TestWM4Codebook(t *testing.T) {
	table := newQuantTable()
	for s := 1; s <= 18; s++ {
		for i := range 256 {
			x := int(int8(i))
			q := signedCode(table.code[s][i])
			if q < -7 || q > 7 || x*q < 0 {
				t.Fatal(x, s, q)
			}
			d := x - q*s
			for other := -7; other <= 7; other++ {
				e := x - other*s
				if d*d > e*e || table.cost[s][i] != d*d {
					t.Fatalf("x=%d step=%d q=%d", x, s, q)
				}
			}
		}
	}
	var in, out [32]byte
	if table.group(in[:], out[:]) != 1 || out != in {
		t.Fatal("zero group")
	}
	for i := range in {
		in[i] = byte(int8(18 * (i%15 - 7)))
	}
	if table.group(in[:], out[:]) != 18 {
		t.Fatal("missing exact scale")
	}
	for i, v := range out {
		if 18*signedCode(v) != int(int8(in[i])) {
			t.Fatal(i, v)
		}
	}
}

func TestWM4Prune(t *testing.T) {
	raw := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	q := []byte{0, 1, 1, 1, 1, 1, 1, 1}
	tmp := make([]rankedWeight, 8)
	norm := []float64{1, 1, 1, 1, 1, 0, 0, 0}
	cases := []struct {
		energy []float64
		want   []byte
	}{
		{nil, []byte{0, 0, 0, 0, 1, 1, 1, 1}},
		{norm, []byte{0, 1, 1, 1, 1, 0, 0, 0}},
	}
	for _, c := range cases {
		a := slices.Clone(q)
		if pruneRow(raw, a, tmp, 4, c.energy, nil) != 3 || !bytes.Equal(a, c.want) {
			t.Fatal(a)
		}
		if pruneRow(raw, a, tmp, 3, c.energy, nil) != 0 {
			t.Fatal("restored a natural zero")
		}
	}
	clone := func() []byte {
		a := slices.Clone(q)
		if pruneRow(raw, a, tmp, 4, nil, rand.New(rand.NewPCG(42, 0))) != 3 || a[0] != 0 || bytes.Count(a, []byte{0}) != 4 {
			t.Fatal(a)
		}
		return a
	}
	if !bytes.Equal(clone(), clone()) {
		t.Fatal("random masks not reproducible")
	}
}

// Invert the actual bitstream independently of the encoder, including
// cross-byte sign bits and deltas above the signed-nibble range.
func TestWM4Patch(t *testing.T) {
	rng := rand.New(rand.NewPCG(9, 2))
	var stats WM4Cost
	for i := range 2000 {
		var parent, codes [32]byte
		for j := range parent {
			x := rng.IntN(15) - 7
			y := x
			switch i % 7 {
			case 0:
				y = rng.IntN(15) - 7
			case 1:
				if j%3 != 0 {
					y = 0
				}
			case 2:
			case 3, 4, 5:
				if j%3 == 1 {
					step := []int{1, 2, 7}[i%7-3]
					if y > 0 {
						step = -step
					}
					y += step
				}
			case 6:
				if j == 31 {
					x = -7
					y = 7
				}
			}
			parent[j] = byte(x) & 15
			codes[j] = byte(y) & 15
		}
		b := selectBlock(codes[:], parent[:])
		buf := b.append(nil, 17, &stats)
		if len(buf) != b.size()+1 || len(buf) > 17 || buf[0]&31 != 17 {
			t.Fatalf("invalid frame %x", buf)
		}
		mode := buf[0] >> 5
		buf = buf[1:]
		mask := uint32(math.MaxUint32)
		if mode == 2 {
			mask = 0
		} else if mode > 0 {
			mask = le.Uint32(buf)
			buf = buf[4:]
		}
		width := []int{4, 4, 0, 1, 2, 4}[mode]
		bit := 0
		for j := range codes {
			v := 0
			if (mask>>j)&1 != 0 {
				c := (int(buf[bit/8]) >> (bit % 8)) & ((1 << width) - 1)
				bit += width
				if width == 4 {
					v = c
					if c > 7 {
						v -= 16
					}
				} else {
					v = 1 + c/2
					if c%2 == 1 {
						v = -v
					}
				}
			}
			if mode >= 2 {
				v += signedCode(parent[j])
			}
			if v != signedCode(codes[j]) {
				t.Fatalf("block %d mode %d column %d: %d != %d", i, mode, j, v, signedCode(codes[j]))
			}
		}
		if (bit+7)/8 != len(buf) {
			t.Fatal("trailing bytes")
		}
	}
	for i, n := range stats.Modes {
		if n == 0 {
			t.Fatalf("untested mode %d", i)
		}
	}
}

func TestWM4RowPatchesKeepScaleChanges(t *testing.T) {
	// Three 64-column rows, same codes but child 1 has a different second scale.
	codes := bytes.Repeat([]byte{5}, 3*64)
	var st WM4Cost
	out := appendRowPatch(nil, codes, []byte{5, 6, 5, 8, 5, 6}, 0, 1, 64, &st)
	if !bytes.Equal(out[34:], []byte{1, 1, 64 | 8, 0}) || st.Terms != 64 {
		t.Fatalf("missing scale update: %x", out)
	}
}

func TestWM4BadFiles(t *testing.T) {
	if _, err := NewWM4([]byte{}, true); err == nil {
		t.Fatal("accepted empty model")
	}
	for _, p := range [][]byte{nil, []byte("WM4\x01\x00\x11\x00\x00"), []byte("WM4\x01\x00\x11\x00\x00x")} {
		if _, _, e := RepackWM4(p, "row"); e == nil {
			t.Fatal("accepted truncated weights")
		}
	}
	w := WM4{layout: models["hundred"]}
	if _, err := w.readEnergy(nil); err == nil {
		t.Fatal("short calibration accepted")
	}
	e := make([]byte, 5*8*(w.layout.f+w.layout.d))
	le.PutUint64(e, math.Float64bits(math.NaN()))
	if _, err := w.readEnergy(e); err == nil {
		t.Fatal("NaN accepted")
	}
}
