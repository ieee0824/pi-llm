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

var rdModes = []string{"Mix", "Once", "Near", "Far", "Gold"}

// Keep the first six teacher subsets comparable to the earlier study.
var rdParts = []string{"all", "reuse", "second", "third", "kanji2", "novel", "second_near", "second_far"}

type rdLine struct {
	Digest string
	Text   [5]frGen
	Third  [5]int
	Score  [8]rpAnswer
	First  [2]int
}
type rdResult struct {
	Name, Weight, Input string
	Rows                []rdLine
}

// Mix and Once use the preceding study's frozen implementations.
func rdModify(p []float64, h *outputHistory, k int) {
	switch k {
	case 0, 1:
		rpModify(p, h, 1+k*2)
	case 2, 3:
		h.discountByDistance(p, k == 3)
	default:
		panic("mode")
	}
}

func rdGenerate(m *model, c pixelCodec, a []symbol, mode int) string {
	d := decoder(m, c)
	h, mem := recallStart(d, a)
	var out strings.Builder
	var v outputHistory
	t := &tape{eval: true}
	for j := range frBody {
		p, e := recallDistribution(t.linear(m.emb, h).x[256:], h.x, mem, .06, 12)
		mustWiki(e)
		rdModify(p, &v, mode)
		id := slices.Index(p, slices.Max(p))
		out.WriteRune(c.letters[id])
		v.push(id)
		if j+1 < frBody {
			h = d.push(symbol{256 + id, -1, -1, -1})
		}
	}
	return out.String()
}
func rdTeacher(m *model, c pixelCodec, a []symbol, r *rdLine) []string {
	d := decoder(m, c)
	h, mem := recallStart(d, a[:frOpen])
	var v outputHistory
	tape := &tape{eval: true}
	prompt := pgText(c, a[:frOpen])
	letters := []rune(pgText(c, a))
	counts, last := map[string]int{}, map[string]int{}
	r.First = [2]int{-1, -1}
	var examples []string
	for i, y := range a[frOpen:] {
		j := i + frOpen
		freq, dist := 0, 0
		if i >= 3 {
			fourGram := string(letters[j-3 : j+1])
			freq = counts[fourGram]
			counts[fourGram]++
			dist = i - last[fourGram]
			last[fourGram] = i
		}
		kanji := unicode.Is(unicode.Han, letters[j]) && unicode.Is(unicode.Han, letters[j-1]) && strings.Contains(prompt, string(letters[j-1:j+1]))
		base, e := recallDistribution(tape.linear(m.emb, h).x[256:], h.x, mem, .06, 12)
		mustWiki(e)
		use := [8]bool{true, freq >= 1, freq == 1, freq >= 2, kanji, freq == 0, freq == 1 && dist <= 16, freq == 1 && dist > 16}
		for k, yes := range use {
			r.Score[k].Count += qBool(yes)
		}
		var best [4]int
		id := y[0] - 256
		for k := range 4 {
			p := slices.Clone(base)
			rdModify(p, &v, k)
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
		if freq >= 1 && (best[0] == id) != (best[3] == id) {
			direction := qBool(best[0] == id)
			if r.First[direction] < 0 {
				r.First[direction] = i
				examples = append(examples, fmt.Sprintf("%d@%d %s → %c/%c 正解%c", direction, i, string(letters[j-8:j]), c.letters[best[0]], c.letters[best[3]], c.letters[id]))
			}
		}
		v.push(id)
		if i+1 < frBody {
			h = d.push(y)
		}
	}
	return examples
}
func rdCheck(t *testing.T, x rdResult, c pixelCodec, test [][]symbol) {
	rows := pgCSV(t, rdRoot+x.Name+"-local.csv", 9)
	if len(rows) != len(test) || len(x.Rows) != len(rows) || x.Input != rdInput {
		t.Fatal("count")
	}
	for i, row := range rows {
		r := x.Rows[i]
		if row[0] != pgDocs[i/rdN] || qInt(row[1]) != i%rdN || row[2] != pgText(c, test[i][:frOpen]) || row[7] != pgText(c, test[i][frOpen:]) || ulDigest(row[2]+row[7]) != r.Digest {
			t.Fatal("row", i)
		}
		for k, s := range row[3:8] {
			if r.Text[k] != frClassify(row[2], s) || r.Third[k] != rpThird([]rune(s)) {
				t.Fatal("continuation", i, k)
			}
		}
		if r.Score[6].Count+r.Score[7].Count != r.Score[2].Count || r.Score[1].Count != r.Text[4].Dup4 || r.Third[4] != r.Score[3].Count {
			t.Fatal("gold repeat mismatch")
		}
	}
}
func TestReuseDistanceEval(t *testing.T) {
	seeds := os.Getenv("RD_EVAL")
	if seeds == "" {
		t.Skip("RD_EVAL=42,77,123")
	}
	t.Chdir("../..")
	for _, seed := range ulSeed(seeds) {
		m, c, w := ncWeights(t, "Calm", seed)
		test := rdRows(t, c)
		key := pgName("Calm", seed)
		path := rdRoot + key
		if _, e := os.Stat(path + "-eval.json"); e == nil {
			var x rdResult
			pgJSON(path+"-eval.json", &x)
			if x.Name != key || x.Weight != w {
				t.Fatal("weight mismatch")
			}
			rdCheck(t, x, c, test)
			fmt.Println("checked", key)
			continue
		} else if !os.IsNotExist(e) {
			t.Fatal(e)
		}
		x := rdResult{key, w, rdInput, make([]rdLine, len(test))}
		lines := make([][]string, len(test))
		start := time.Now()
		for source := range pgDocs {
			pgParallel(rdN, func(i int) {
				i += source * rdN
				r := &x.Rows[i]
				seq := test[i]
				prompt := pgText(c, seq[:frOpen])
				r.Digest = ulDigest(pgText(c, seq))
				examples := rdTeacher(m, c, seq, r)
				lines[i] = []string{pgDocs[source], fmt.Sprint(i % rdN), prompt}
				for j := range rdModes {
					var s string
					if j == 4 {
						s = pgText(c, seq[frOpen:])
					} else {
						s = rdGenerate(m, c, seq[:frOpen], j)
					}
					lines[i] = append(lines[i], s)
					r.Text[j] = frClassify(prompt, s)
					r.Third[j] = rpThird([]rune(s))
				}
				lines[i] = append(lines[i], strings.Join(examples, " / "))
			})
			var cycles, dup, third, correct [5]int
			n := 0
			for _, r := range x.Rows[source*rdN : (source+1)*rdN] {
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
		mustWiki(dst.Write([]string{"source", "row", "prompt", "Mix", "Once", "Near", "Far", "Gold", "changed"}))
		mustWiki(dst.WriteAll(lines))
		mustWiki(os.WriteFile(path+"-local.csv", raw.Bytes(), 0600))
		rdCheck(t, x, c, test)
		mustWiki(saveJSON(path+"-eval.json", x))
	}
}

func TestReuseDistanceParity(t *testing.T) {
	if os.Getenv("RD_PARITY") != "1" {
		t.Skip("RD_PARITY=1")
	}
	t.Chdir("../..")
	m, c, _ := ncWeights(t, "Calm", 42)
	dev := ncRows(t, c, "dev")
	for _, i := range []int{0, 64} {
		a := slices.Concat(dev[i], dev[i+1], dev[i+2])[:frOpen+frBody]
		copy(a[64:69], a[50:55])
		copy(a[86:91], a[68:73])
		copy(a[104:132], a[60:88])
		copy(a[140:156], a[60:76])
		var r rdLine
		var reference rpLine
		rdTeacher(m, c, a, &r)
		rpTeacher(m, c, a, &reference)
		for z, x := range reference.Score {
			y := r.Score[z]
			if x.Count != y.Count || x.Correct[1] != y.Correct[0] || x.Correct[3] != y.Correct[1] || x.Bits[1] != y.Bits[0] || x.Bits[3] != y.Bits[1] {
				t.Fatal("scores", i, z)
			}
		}
		if r.Score[6].Count == 0 || r.Score[7].Count == 0 || r.Score[6].Count+r.Score[7].Count != r.Score[2].Count {
			t.Fatal("distance")
		}
		for k, j := range []int{1, 3} {
			if rpGenerate(m, c, a[:frOpen], j) != rdGenerate(m, c, a[:frOpen], k) {
				t.Fatal("old output", i, k)
			}
		}
		fmt.Printf("dev %d: identical Mix and Once, second use near=%d far=%d\n", i, r.Score[6].Count, r.Score[7].Count)
	}
}
