//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
)

var rpModes = []string{"Key", "Mix", "Late", "Once", "Gold"}
var rpParts = []string{"all", "reuse", "second", "third", "kanji2", "novel"}

type rpAnswer struct {
	Correct [4]int
	Bits    [4]float64
	Count   int
}
type rpLine struct {
	Digest string
	Text   [5]frGen
	Third  [5]int
	Score  [6]rpAnswer
	First  [2]int
}
type rpResult struct {
	Name, Weight, Input string
	Rows                []rpLine
}

type rpMark struct{ length, count int }

// Always penalize extensions of a 6-letter match. For shorter matches,
// Once acts on the third or later occurrence of the candidate four-gram.
// Count distinct starting positions, not just distinct suffix lengths.
func rpAdjust(p []float64, v []int, once bool) {
	v = v[max(0, len(v)-256):]
	if len(v) < 4 {
		return
	}
	matches := map[int]rpMark{}
	for i := 3; i < len(v); i++ {
		l := 0
		for l < min(i, 6) && v[i-l-1] == v[len(v)-l-1] {
			l++
		}
		if l < 3 {
			continue
		}
		id := v[i]
		a := matches[id]
		a.length = max(l, a.length)
		a.count++
		matches[id] = a
	}
	changed := false
	for id, a := range matches {
		if a.length >= 6 || once && a.count >= 2 {
			p[id] = math.Ldexp(p[id], -(1 << (a.length - 3)))
			changed = true
		}
	}
	if !changed {
		return
	}
	total := 0.
	for _, v := range p {
		total += v
	}
	for i := range p {
		p[i] /= total
	}
}
func rpModify(p []float64, h *outputHistory, mode int) {
	switch mode {
	case 0:
	case 1:
		h.discount(p)
	case 2, 3:
		rpAdjust(p, h.ids[:h.n], mode == 3)
	default:
		panic("mode")
	}
}
func rpThird(s []rune) int {
	counts := map[string]int{}
	n := 0
	for j := 3; j < len(s); j++ {
		k := string(s[j-3 : j+1])
		counts[k]++
		n += qBool(counts[k] >= 3)
	}
	return n
}
func rpGenerate(m *model, c pixelCodec, a []symbol, mode int) string {
	d := decoder(m, c)
	h, mem := recallStart(d, a)
	var out strings.Builder
	var v outputHistory
	t := &tape{eval: true}
	for j := range frBody {
		p, e := recallDistribution(t.linear(m.emb, h).x[256:], h.x, mem, .06, 12)
		mustWiki(e)
		rpModify(p, &v, mode)
		id := slices.Index(p, slices.Max(p))
		out.WriteRune(c.letters[id])
		v.push(id)
		if j+1 < frBody {
			h = d.push(symbol{256 + id, -1, -1, -1})
		}
	}
	return out.String()
}
func rpTeacher(m *model, c pixelCodec, a []symbol, r *rpLine) []string {
	d := decoder(m, c)
	h, mem := recallStart(d, a[:frOpen])
	var v outputHistory
	tape := &tape{eval: true}
	prompt := pgText(c, a[:frOpen])
	letters := []rune(pgText(c, a))
	counts := map[string]int{}
	r.First = [2]int{-1, -1}
	var examples []string
	for i, y := range a[frOpen:] {
		j := i + frOpen
		freq := 0
		if i >= 3 {
			fourGram := string(letters[j-3 : j+1])
			freq = counts[fourGram]
			counts[fourGram]++
		}
		kanji := unicode.Is(unicode.Han, letters[j]) && unicode.Is(unicode.Han, letters[j-1]) && strings.Contains(prompt, string(letters[j-1:j+1]))
		base, e := recallDistribution(tape.linear(m.emb, h).x[256:], h.x, mem, .06, 12)
		mustWiki(e)
		use := [6]bool{true, freq >= 1, freq == 1, freq >= 2, kanji, freq == 0}
		for k, yes := range use {
			r.Score[k].Count += qBool(yes)
		}
		var best [4]int
		id := y[0] - 256
		for k := range 4 {
			p := slices.Clone(base)
			rpModify(p, &v, k)
			best[k] = slices.Index(p, slices.Max(p))
			loss := -math.Log2(p[id])
			if !(loss >= -1e-9 && loss < 1e6) {
				panic("bad probability")
			}
			for z, yes := range use {
				if yes {
					r.Score[z].Bits[k] += loss
					r.Score[z].Correct[k] += qBool(best[k] == id)
				}
			}
		}
		if freq >= 1 && (best[1] == id) != (best[3] == id) {
			direction := qBool(best[1] == id)
			if r.First[direction] < 0 {
				r.First[direction] = i
				examples = append(examples, fmt.Sprintf("%d@%d %s → %c/%c 正解%c", direction, i, string(letters[j-8:j]), c.letters[best[1]], c.letters[best[3]], c.letters[id]))
			}
		}
		v.push(id)
		if i+1 < frBody {
			h = d.push(y)
		}
	}
	return examples
}
func rpCheck(t *testing.T, x rpResult, c pixelCodec, test [][]symbol) {
	rows := pgCSV(t, rpRoot+x.Name+"-local.csv", 9)
	if len(rows) != len(test) || len(x.Rows) != len(rows) || x.Input != rpInput {
		t.Fatal("count")
	}
	for i, row := range rows {
		r := x.Rows[i]
		if row[0] != pgDocs[i/rpN] || qInt(row[1]) != i%rpN || row[2] != pgText(c, test[i][:frOpen]) || row[7] != pgText(c, test[i][frOpen:]) || ulDigest(row[2]+row[7]) != r.Digest {
			t.Fatal("row", i)
		}
		for k, s := range row[3:8] {
			if r.Text[k] != frClassify(row[2], s) || r.Third[k] != rpThird([]rune(s)) {
				t.Fatal("continuation", i, k)
			}
		}
		if r.Score[1].Count != r.Text[4].Dup4 || r.Third[4] != r.Score[3].Count {
			t.Fatal("gold repeat mismatch")
		}
	}
}
func TestShortReuseEval(t *testing.T) {
	seeds := os.Getenv("RP_EVAL")
	if seeds == "" {
		t.Skip("RP_EVAL=42,77,123")
	}
	t.Chdir("../..")
	for _, seed := range ulSeed(seeds) {
		m, c, w := ncWeights(t, "Calm", seed)
		test := rpRows(t, c)
		key := pgName("Calm", seed)
		path := rpRoot + key
		if _, e := os.Stat(path + "-eval.json"); e == nil {
			var x rpResult
			pgJSON(path+"-eval.json", &x)
			if x.Name != key || x.Weight != w {
				t.Fatal("weight mismatch")
			}
			rpCheck(t, x, c, test)
			fmt.Println("checked", key)
			continue
		} else if !os.IsNotExist(e) {
			t.Fatal(e)
		}
		x := rpResult{key, w, rpInput, make([]rpLine, len(test))}
		lines := make([][]string, len(test))
		start := time.Now()
		for source := range pgDocs {
			pgParallel(rpN, func(i int) {
				i += source * rpN
				r := &x.Rows[i]
				seq := test[i]
				prompt := pgText(c, seq[:frOpen])
				r.Digest = ulDigest(pgText(c, seq))
				examples := rpTeacher(m, c, seq, r)
				lines[i] = []string{pgDocs[source], fmt.Sprint(i % rpN), prompt}
				for j := range rpModes {
					var s string
					if j == 4 {
						s = pgText(c, seq[frOpen:])
					} else {
						s = rpGenerate(m, c, seq[:frOpen], j)
					}
					lines[i] = append(lines[i], s)
					r.Text[j] = frClassify(prompt, s)
					r.Third[j] = rpThird([]rune(s))
				}
				lines[i] = append(lines[i], strings.Join(examples, " / "))
			})
			var cycles, dup, third, correct [5]int
			n := 0
			for _, r := range x.Rows[source*rpN : (source+1)*rpN] {
				n += r.Score[1].Count
				for k, g := range r.Text {
					cycles[k] += g.Cycle
					dup[k] += g.Dup4
					third[k] += r.Third[k]
					if k < 4 {
						correct[k] += r.Score[1].Correct[k]
					}
				}
			}
			fmt.Printf("%s %s %s cycles=%v dup=%v third=%v correct=%v/%d %.1fs\n", time.Now().Format(time.RFC3339), key, pgDocs[source], cycles, dup, third, correct[:4], n, time.Since(start).Seconds())
		}
		var raw bytes.Buffer
		dst := csv.NewWriter(&raw)
		mustWiki(dst.Write([]string{"source", "row", "prompt", "Key", "Mix", "Late", "Once", "Gold", "changed"}))
		mustWiki(dst.WriteAll(lines))
		mustWiki(os.WriteFile(path+"-local.csv", raw.Bytes(), 0600))
		rpCheck(t, x, c, test)
		mustWiki(saveJSON(path+"-eval.json", x))
	}
}

func TestShortReuseParity(t *testing.T) {
	if os.Getenv("RP_PARITY") != "1" {
		t.Skip("RP_PARITY=1")
	}
	t.Chdir("../..")
	m, c, _ := ncWeights(t, "Calm", 42)
	dev := ncRows(t, c, "dev")
	var worst float64
	for _, i := range []int{0, 64} {
		a := slices.Concat(dev[i], dev[i+1], dev[i+2])[:frOpen+frBody]
		copy(a[104:132], a[60:88])
		copy(a[140:156], a[60:76])
		var r rpLine
		rpTeacher(m, c, a, &r)
		ref := frTeacher(m, c, a)
		for _, pair := range [][2]int{{0, 0}, {1, 4}, {4, 3}} {
			x, y := r.Score[pair[0]], ref[pair[1]]
			if x.Count != y.N || x.Correct[0] != y.Hits[1] || x.Correct[1] != y.Hits[3] {
				t.Fatal("predictions")
			}
			worst = max(worst, math.Abs(x.Bits[0]-y.Bits[1]), math.Abs(x.Bits[1]-y.Bits[3]))
		}
		for k := range 2 {
			s, e := produceRecall(m, c, pgText(c, a[:frOpen]), frBody, .06, 12, k == 1)
			if e != nil || rpGenerate(m, c, a[:frOpen], k) != s {
				t.Fatal("original modes", k)
			}
		}
	}
	if worst > 1e-7 {
		t.Fatal("loss", worst)
	}
	fmt.Println("Key and Mix match on two development prefixes; max bits error", worst)
}
