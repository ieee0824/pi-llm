package train

import (
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

// Grow the intermediate dimension, keeping the model width and KV layout fixed.
// The auxiliary model is only a set of views for AdamW. Zeroing old gradients
// would still allow weight decay to modify pre-existing rows.
func growRailFFN(base *model, extra, seed int) (*model, *model) {
	s := base.shape
	s.f += extra
	wide := newModel(s, seed)
	added := &model{w: map[string]vec{}}
	register := func(k string, v vec) {
		added.names = append(added.names, k)
		added.w[k] = v
	}
	for _, k := range base.names {
		x, y := base.w[k], wide.w[k]
		if len(x.x) == len(y.x) {
			copy(y.x, x.x)
			continue
		}
		if strings.HasSuffix(k, ".down.weight") {
			for i := range base.d {
				copy(y.x[i*s.f:i*s.f+base.f], x.x[i*base.f:(i+1)*base.f])
				delta := y.part(i*s.f+base.f, extra)
				clear(delta.x)
				register(fmt.Sprintf("%s/%d", k, i), delta)
			}
		} else {
			// In each new channel both gate and up keep their random start.
			copy(y.x, x.x)
			register(k, y.part(len(x.x), len(y.x)-len(x.x)))
		}
	}
	return wide, added
}

func growthFrozen(t *testing.T, base, wide *model) {
	t.Helper()
	for _, k := range base.names {
		x, y := base.w[k].x, wide.w[k].x
		if strings.HasSuffix(k, ".down.weight") {
			for i := range base.d {
				if !slices.Equal(x[i*base.f:(i+1)*base.f], y[i*wide.f:i*wide.f+base.f]) {
					t.Fatalf("changed %s row %d", k, i)
				}
			}
		} else if !slices.Equal(x, y[:len(x)]) {
			t.Fatal("changed", k)
		}
	}
}

func growthGrads(m *model) (float64, float64, float64) {
	var ss [3]float64
	for _, k := range m.names {
		j := 0
		if strings.Contains(k, ".gate.") {
			j = 1
		}
		if strings.Contains(k, ".up.") {
			j = 2
		}
		for _, v := range m.w[k].g {
			ss[j] += float64(v) * float64(v)
		}
	}
	return math.Sqrt(ss[0]), math.Sqrt(ss[1]), math.Sqrt(ss[2])
}

// Independent incremental check on every vocabulary item at every position.
func growthDiff(c pixelCodec, base, wide *model, prompt string) (maxAbs float64, changed int) {
	tr := &tape{eval: true}
	a, b := decoder(base, c), decoder(wide, c)
	for _, v := range c.encode(prompt) {
		x := tr.linear(base.emb, a.push(v)).x
		y := tr.linear(wide.emb, b.push(v)).x
		for j, f := range x {
			maxAbs = max(maxAbs, math.Abs(float64(f-y[j])))
		}
		if slices.Index(x, slices.Max(x)) != slices.Index(y, slices.Max(y)) {
			changed++
		}
	}
	return maxAbs, changed
}

func TestRailGrowIdentity(t *testing.T) {
	c := codec("A", "父が兄に本を渡した。")
	base := c.model(3, 16, 24)
	for _, l := range []pixelLoop{"", "W2"} {
		c.Loop = l
		wide, delta := growRailFFN(base, 2, 42)
		if delta.count() != 5*2*16*3 || wide.count() != base.count()+delta.count() {
			t.Fatal("bad size")
		}
		if diff, _ := growthDiff(c, base, wide, c.Alphabet); diff != 0 {
			t.Fatal(l, diff)
		}
		opt := newOptimizer(delta)
		for i := range 2 {
			wide.clear()
			r := c.reference(wide, c.encode(c.Alphabet))
			d, g, u := growthGrads(delta)
			if !(d > 0) || i == 0 && (g != 0 || u != 0) || i == 1 && !(g > 0 && u > 0) {
				t.Fatal(l, i, d, g, u)
			}
			if e := opt.update(r.n, i, .003, true); e != nil {
				t.Fatal(e)
			}
		}
		growthFrozen(t, base, wide)
		if diff, _ := growthDiff(c, base, wide, c.Alphabet); !(diff > 0) {
			t.Fatal(l, diff)
		}
	}
}

type growthResult struct {
	bits      float64
	wins, top int
	picks     string
}

// Score just the first answer character. Count two-choice wins separately
// from the full-vocabulary loss used to train the added channels.
func growthQuestions(m *model, c pixelCodec, people [2]string, item string, train bool) growthResult {
	var result growthResult
	if train {
		m.clear()
	}
	for side := range 2 {
		fact := people[side] + "が" + people[1-side] + "に" + item + "を渡した。"
		for role, cue := range []string{"渡したのは", "受け取ったのは"} {
			tr := &tape{eval: !train}
			var h []vec
			for _, z := range c.encode(fact + cue) {
				h = append(h, c.input(m, tr, z))
			}
			for range c.Loop.passes() {
				h = m.cyclicPass(tr, h, 0, c.Loop)
			}
			logits := tr.linear(m.emb, tr.norm(m.final, h[len(h)-1]))
			answer := side ^ role
			ref := c.ids[[]rune(people[answer])[0]]
			other := c.ids[[]rune(people[1-answer])[0]]
			switch {
			case logits.x[ref] > logits.x[other]:
				result.wins++
				result.picks += people[answer]
			case logits.x[ref] < logits.x[other]:
				result.picks += people[1-answer]
			default:
				result.picks += "="
			}
			loss, hit := crossEntropy(logits, ref)
			result.bits += loss / 4 / math.Ln2
			if hit {
				result.top++
			}
			if train {
				tr.back()
			}
		}
	}
	return result
}

func TestRailGrowCheckpoint(t *testing.T) {
	if os.Getenv("RAIL_GROW") != "1" {
		t.Skip("RAIL_GROW=1 with local Pixel A, D and W2 checkpoints")
	}
	t.Chdir("../..")
	manifest, err := os.ReadFile(loopArchive + "SHA256SUMS")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []struct{ name, path string }{
		{"A", "build/long-ja/final/model"},
		{"W1-42", fitRoot + "D-2048"},
		{"W2-42", loopRoot + "W2-42-2048"},
	} {
		t.Run(a.name, func(t *testing.T) {
			for _, ext := range []string{".json", ".safetensors"} {
				path := a.path + ext
				data, e := os.ReadFile(path)
				if e != nil || !strings.Contains(string(manifest), fmt.Sprintf("%x  %s\n", sha256.Sum256(data), path)) {
					t.Fatal("unexpected checkpoint", path, e)
				}
			}
			base, c, err := loadPixel(a.path)
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range "父が兄に本を渡した。受け取っのは手紙娘母" + railDiary {
				if _, ok := c.ids[r]; !ok {
					t.Fatalf("unknown %c", r)
				}
			}
			wide, delta := growRailFFN(base, 2, 42)
			if base.f != 320 || wide.count() != 999492 || delta.count() != 2880 || len(c.encode(railDiary)) != 128 {
				t.Fatal("configuration")
			}
			growthFrozen(t, base, wide)
			diff, changed := growthDiff(c, base, wide, railDiary)
			t.Logf("width %d -> %d, parameters %d + %d, initial delta %.9g changed %d", base.f, wide.f, base.count(), delta.count(), diff, changed)
			if diff != 0 || changed != 0 {
				t.Fatal("not equivalent")
			}
			opt := newOptimizer(delta)
			pair, other := [2]string{"父", "兄"}, [2]string{"母", "娘"}
			var initial float64
			for step := 0; step <= 32; step++ {
				train := growthQuestions(wide, c, pair, "本", step < 32)
				if !finite(train.bits) {
					t.Fatal(step, train.bits)
				}
				if step == 0 || step == 32 {
					for i, r := range []growthResult{
						train,
						growthQuestions(wide, c, pair, "手紙", false),
						growthQuestions(wide, c, other, "本", false),
						growthQuestions(wide, c, other, "手紙", false),
					} {
						if !finite(r.bits) {
							t.Fatal(step, i, r)
						}
						t.Logf("%s %d %s %.6f bits, choice %d/4 %s, top1 %d/4", a.name, step, []string{"train", "item", "people", "both"}[i], r.bits, r.wins, r.picks, r.top)
					}
					if step == 0 {
						initial = train.bits
					} else {
						if train.bits >= initial {
							t.Fatal("did not lower training loss")
						}
						break
					}
				}
				if step < 2 {
					d, g, u := growthGrads(delta)
					t.Logf("backward %d down %.6g gate %.6g up %.6g", step+1, d, g, u)
					if !(d > 0) || step == 0 && (g != 0 || u != 0) || step == 1 && !(g > 0 && u > 0) {
						t.Fatal("gradient path")
					}
				}
				if e := opt.update(4, step, .003, true); e != nil {
					t.Fatal(e)
				}
			}
			growthFrozen(t, base, wide)
			diff, changed = growthDiff(c, base, wide, railDiary)
			t.Logf("frozen weights match, final delta %.8g changed %d/128", diff, changed)
		})
	}
}
