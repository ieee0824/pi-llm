package train

import (
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPixelRecall(t *testing.T) {
	c := codec("A", "山空。")
	c.Loop = "W2"
	m := c.model(9003, 96, 0)
	path := filepath.Join(t.TempDir(), "recall")
	if err := m.export(path + ".safetensors"); err != nil {
		t.Fatal(err)
	}
	if err := saveJSON(path+".json", c); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"山", "☃☃", "山☃", "山空空。"} {
		want, e := PixelText(path, p, 6)
		if e != nil {
			t.Fatal(e)
		}
		v, e := PixelRecallText(path, p, 6, 0, 12)
		if e != nil || v != want {
			t.Fatal("disabled", v, want, e)
		}
		if p != "山空空。" {
			v, e = PixelRecallText(path, p, 6, .3, 12)
			if e != nil || v != want {
				t.Fatal("no eligible characters", v, want, e)
			}
		}
	}
	for _, p := range []string{"山空空。", "山☃空☃", strings.Repeat("山", 40) + strings.Repeat("空", 31)} {
		got, e := PixelRecallText(path, p, 6, 1, 0)
		if e != nil || got != "空空空空空空" {
			t.Fatal(p, got, e)
		}
	}
	for _, v := range [][2]float64{{-.1, 12}, {1.1, 0}, {1, -1}, {math.NaN(), 1}, {0, math.NaN()}, {1, math.Inf(1)}} {
		if _, err := PixelRecallText(path, "山", 1, v[0], v[1]); err == nil {
			t.Fatal("range", v)
		}
	}
	for _, p := range []string{"", string([]byte{0xff})} {
		if _, e := PixelRecallText(path, p, 1, .03, 12); e == nil {
			t.Fatal("invalid prompt")
		}
	}
	if _, e := PixelRecallText(path, "山", -1, .03, 12); e == nil {
		t.Fatal("count")
	}
}
func TestRecallPairs(t *testing.T) {
	c := codec("A", "日月火")
	c.Loop = "W2"
	m := c.model(9003, 96, 0)
	a := c.encode("日月火")
	_, entries := recallStart(decoder(m, c), a)
	d := decoder(m, c)
	if len(entries) != 2 {
		t.Fatal("slots")
	}
	for j, e := range entries {
		if !slices.Equal(e.key, recallUnit(d.push(a[j]).x)) || e.letter != a[j+1][0]-256 {
			t.Fatal("future leakage", j)
		}
	}
	z := []float32{2, 1, 0}
	k := []float32{0, 2}
	v := []recallEntry{{[]float32{1, 0}, 0}, {[]float32{0, 1}, 2}, {[]float32{1, 0}, 0}}
	if x, e := recallBest(z, k, v, .9, 64); e != nil || x != 2 {
		t.Fatal("similarity", x, e)
	}
	if x, e := recallBest(z, k, v, .9, 0); e != nil || x != 0 {
		t.Fatal("counts", x, e)
	}
	if _, e := recallBest([]float32{float32(math.NaN())}, k, v, .9, 1); e == nil {
		t.Fatal("invalid logits")
	}
}

// Compare each candidate against all earlier slices independently.
func TestOutputDiscount(t *testing.T) {
	check := func(ids []int) {
		var h outputHistory
		for _, id := range ids {
			h.push(id)
		}
		ids = ids[max(0, len(ids)-256):]
		p := []float64{.5, .3, .2}
		want := slices.Clone(p)
		var total float64
		for id := range want {
			for n := 6; n >= 3; n-- {
				matched := false
				for i := n; i < len(ids); i++ {
					if ids[i] == id && slices.Equal(ids[i-n:i], ids[len(ids)-n:]) {
						matched = true
						break
					}
				}
				if matched {
					want[id] /= []float64{2, 4, 16, 256}[n-3]
					break
				}
			}
			total += want[id]
		}
		h.discount(p)
		for j, x := range p {
			if !(math.Abs(x-want[j]/total) < 1e-14 && x > 0) {
				t.Fatalf("length %d: %v %v", len(ids), p, want)
			}
		}
	}
	for n := 0; n <= 11; n++ {
		for mask := 0; mask < 1<<n; mask++ {
			a := make([]int, n)
			for j := range a {
				a[j] = (mask >> j) & 1
			}
			check(a)
		}
	}
	check(append([]int{1, 1, 1, 2}, append(make([]int, 253), 1, 1, 1)...))
	check(append([]int{1, 1, 1, 2}, append(make([]int, 249), 1, 1, 1)...))
}
