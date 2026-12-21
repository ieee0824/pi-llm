package train

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

const loopRoot = "build/yamanote-loop/"
const loopArchive = "experiments/2026-12-21-yamanote-loop/"

type loopArm struct {
	name    string
	trained pixelLoop // plan at training time, empty for one pass
	eval    pixelLoop
	seed    int // 0 denotes no further training
}

func loopArms() []loopArm {
	out := []loopArm{
		{"A", "", "", 0}, {"A-W2", "", "W2", 0}, {"A-W3", "", "W3", 0}, {"A-M2", "", "M2", 0},
	}
	for _, seed := range []int{42, 77, 123} {
		for _, plan := range []pixelLoop{"", "W2", "M2"} {
			out = append(out, loopArm{loopKey(plan, seed), plan, plan, seed})
		}
	}
	return append(out, loopArm{"D-W2", "", "W2", 42}, loopArm{"D-M2", "", "M2", 42}, loopArm{"W2-off", "W2", "", 42})
}

func loopKey(p pixelLoop, seed int) string {
	if p == "" {
		p = "W1"
	}
	return fmt.Sprintf("%s-%d", p, seed)
}

func selectedLoops(t *testing.T, list string) []loopArm {
	if list == "" {
		t.Skip("opt in with a list of loop arms")
	}
	if list == "all" {
		return loopArms()
	}
	var out []loopArm
	for _, id := range strings.Split(list, ",") {
		i := slices.IndexFunc(loopArms(), func(a loopArm) bool { return a.name == id })
		if i < 0 {
			t.Fatal("unknown arm", id)
		}
		out = append(out, loopArms()[i])
	}
	return out
}

// In both versions, form 1 queries the first mention and form 2 the last.
// Swapping the surface order swaps the cues too. The same two events and
// the same two questions are retained across versions.
func loopFresh() []railPair {
	const gap = "そのころのことをよく覚えている。しばらくの間、誰も何も言わない。しばらくして、私はまた口を開く。ひとまず話を元に戻すことにする。"
	forms := [][4]string{
		{"XがYにZを手渡した。", "XにYがZを手渡した。", "Zを手渡した人は", "Zを受け取った人は"},
		{"私はXからYまで歩いた。", "私がXまで歩いて来たのはYからだ。", "歩き始めた所は", "歩き終えた所は"},
		{"XがZのはYよりも前だ。", "Xに先んじてYがZ。", "二人の中で早かった人は", "二人の中で遅かった人は"},
		{"ZのはXのためだと思われた。だが本当はYのためだ。", "ZのはXのためだった。初めはYのためだと思われていた。", "最初に考えられた原因は", "実際の原因は"},
	}
	var out []railPair
	for j, cond := range []string{"direct", "reverse"} {
		var q [][3]string
		for _, f := range forms {
			q = append(q, [3]string{f[j], f[2+j], f[3-j]})
		}
		out = append(out, railQuerySet(cond, gap, q)...)
	}
	return out
}

func loopProbes() []railPair {
	rows := loopFresh()
	for _, r := range fitProbes() {
		switch r.Condition {
		case "new64", "gap64", "ask64":
			rows = append(rows, r)
		}
	}
	return rows
}

func TestRailLoopSplit(t *testing.T) {
	trainPairs := map[string]bool{}
	used := map[string]bool{}
	for _, r := range append(fitExamples(), fitProbes()...) {
		for _, s := range r.Prompt {
			used[s] = true
		}
	}
	for _, r := range fitExamples() {
		for i := range 2 {
			trainPairs[string([]rune{[]rune(r.End[i])[0], []rune(r.End[1-i])[0]})] = true
		}
	}
	// Each half has 4 tasks × 16 scenes × 2 gaps × 2 cues.
	fresh := loopFresh()
	if len(fresh) != 512 || len(loopProbes()) != 1024 {
		t.Fatal("split length")
	}
	ids := map[string]bool{}
	for i, r := range fresh {
		if ids[r.id()] || r.First != (r.Form == 1) {
			t.Fatal(r.id())
		}
		ids[r.id()] = true
		for j, p := range r.Prompt {
			a, b := string([]rune(r.End[j])[0]), string([]rune(r.End[1-j])[0])
			if trainPairs[a+b] || used[p] || strings.Count(p, a) != 1 || strings.Count(p, b) != 1 || (strings.Index(p, a) < strings.Index(p, b)) != r.First {
				t.Fatal(r.id(), p, a, b)
			}
			used[p] = true
			cut := func(s string) int { return strings.LastIndex(s, "。") + len("。") }
			same := fresh[i^1].Prompt[1-j]
			swapped := fresh[i^257].Prompt[j]
			if p[:cut(p)] != same[:cut(same)] || p[cut(p):] != swapped[cut(swapped):] || r.End != fresh[i^257].End {
				t.Fatal(r.id(), p, same, swapped)
			}
			if strings.HasSuffix(r.Condition, "64") && utf8.RuneCountInString(p)-utf8.RuneCountInString(fresh[i-2].Prompt[j]) != 64 {
				t.Fatal("gap", r)
			}
		}
	}
}

func TestPixelLoopIncremental(t *testing.T) {
	c := codec("A", "姉が妹に傘を手渡した。")
	m := c.model(42, 16, 24)
	s := c.encode("姉が妹に傘を手渡した。")
	tr := &tape{eval: true}
	var x []vec
	for _, z := range s {
		x = append(x, c.input(m, tr, z))
	}
	var baseline []float32
	for _, l := range []pixelLoop{"", "W2", "W3", "M2"} {
		c.Loop = l
		h := x
		for range l.passes() {
			h = m.cyclicPass(tr, h, 0, l)
		}
		d := decoder(m, c)
		for i, z := range s {
			want := tr.norm(m.final, h[i])
			got := d.push(z)
			for j, v := range got.x {
				if !(math.Abs(float64(v-want.x[j])) < 1e-5) {
					t.Fatal(l, i, j, v, want.x[j])
				}
			}
			if i == len(s)-1 {
				if l == "" {
					baseline = got.x
				} else if slices.Equal(baseline, got.x) {
					t.Fatal("no effect", l)
				}
			}
		}
	}
}

func TestPixelLoopMetadata(t *testing.T) {
	for _, meta := range []string{`{"Mode":"A","Loop":"W4"}`, `{"Mode":"C","Loop":"M2"}`} {
		path := t.TempDir() + "/test"
		if e := os.WriteFile(path+".json", []byte(meta), 0644); e != nil {
			t.Fatal(e)
		}
		if _, _, e := loadPixel(path); e == nil || !strings.Contains(e.Error(), "loop") {
			t.Fatal(e)
		}
	}
}

// A pass with physically separate but equal weights should give the same
// output as tied recurrence. Its per-pass gradients must SUM (not average)
// to the tied gradient, including embeddings shared with the vocabulary.
func TestPixelLoopTiedGradient(t *testing.T) {
	for _, p := range []pixelLoop{"W2", "W3"} {
		c := codec("A", "姉が妹に傘を手渡した。")
		c.Loop = p
		seq := c.encode("姉が妹に傘を手渡した。")
		tied := c.model(45, 16, 24)
		target := c.reference(tied, seq)
		var tr tape
		var split []*model
		var x []vec
		for i := range p.passes() {
			m := c.model(45, 16, 24)
			split = append(split, m)
			if i == 0 {
				for _, z := range seq[:len(seq)-1] {
					x = append(x, c.input(m, &tr, z))
				}
			}
			x = m.cyclic(&tr, x, 0)
		}
		m := split[len(split)-1]
		var sum float64
		for i, h := range x {
			loss, _ := crossEntropy(tr.linear(m.emb, tr.norm(m.final, h)), seq[i+1][0])
			sum += loss
		}
		tr.back()
		if target.loss != sum {
			t.Fatalf("%s forward diff %g", p, target.loss-sum)
		}
		var delta, total float64
		for _, k := range tied.names {
			for j, g := range tied.w[k].g {
				var separate float64
				for _, m := range split {
					separate += float64(m.w[k].g[j])
				}
				delta += math.Pow(separate-float64(g), 2)
				total += separate * separate
			}
		}
		rel := math.Sqrt(delta / total)
		if !(rel < 1e-5) {
			t.Fatalf("%s gradient error %g", p, rel)
		}
		t.Logf("%s untied sum relative error %.3g", p, rel)
	}
}

func TestRailLoopScoring(t *testing.T) {
	rows := loopFresh()
	for _, mode := range []string{"oracle", "first", "always-A"} {
		s := map[string]railScore{}
		for _, r := range rows {
			var v railScore
			for i := range 2 {
				winner := i
				if mode == "first" && !r.First {
					winner = 1 - i
				}
				if mode == "always-A" {
					winner = 0
				}
				v.Bits[i][1-winner] = 1
			}
			s[r.id()] = v
		}
		var b strings.Builder
		cells := loopTally(t, mode, s, rows, &b)
		x := fitSumWhere(t, rows, s, "all", loopMatches("fresh64"))
		switch mode {
		case "oracle":
			if x.pct() != 100 || x.solved != 128 || x.both != 256 || x.aligned != 128 {
				t.Fatal(mode, x)
			}
			if strings.Count(b.String(), ",64,64,0,64,64,16\n") != 4 {
				t.Fatal(b.String())
			}
			for _, task := range railTasks {
				if !loopPassed(fitSumWhere(t, rows, s, task.name, loopMatches("fresh64"))) {
					t.Fatal("threshold")
				}
			}
			d, lo, hi := loopDifference([]loopScenes{cells}, []loopScenes{{}})
			if d != 100 || lo != d || hi != d {
				t.Fatal(d, lo, hi)
			}
		case "first":
			if x.pct() != 50 || x.solved != 0 || x.earlier != 128 || x.both != 128 || x.opposite != 128 {
				t.Fatal(mode, x)
			}
			if strings.Count(b.String(), ",64,0,64,0,0,0\n") != 4 {
				t.Fatal(b.String())
			}
		case "always-A":
			if x.pct() != 50 || x.solved != 0 || x.same != 256 || x.both != 0 {
				t.Fatal(mode, x)
			}
			if strings.Count(b.String(), ",64,0,64,32,64,0\n") != 4 {
				t.Fatal(b.String())
			}
		}
	}
}
