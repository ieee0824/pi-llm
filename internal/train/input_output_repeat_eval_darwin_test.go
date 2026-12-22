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

var frModes = []string{"Raw", "Key", "Soft", "Mix", "Old", "Gold"}
var frBases = []string{"New", "Calm"}
var frParts = []string{"all", "first32", "prompt2", "kanji2", "self4"}

type frGen struct {
	Hash                                      string
	Cycle, Tail, Dup4, Prompt4, Longest, Near int
}
type frScore struct {
	N    int
	Hits [4]int
	Bits [4]float64
}
type frSample struct {
	Digest  string
	Out     [6]frGen
	Teacher [5]frScore
}
type frResult struct {
	Name, Weight, Manifest string
	Rows                   []frSample
}

// Test near-repeats separately: at most one substitution, no insertions
// or deletions. The two 12-rune spans must not overlap.
func frNear(v []rune) bool {
	for d := 12; d+12 <= len(v); d++ {
		diff := 0
		for i := 0; i+d < len(v); i++ {
			diff += qBool(v[i] != v[i+d])
			if i >= 12 {
				diff -= qBool(v[i-12] != v[i+d-12])
			}
			if i >= 11 && diff <= 1 {
				return true
			}
		}
	}
	return false
}
func frClassify(prompt, text string) frGen {
	v := []rune(text)
	if len(v) != frBody {
		panic("generation length")
	}
	g := frGen{Hash: ulDigest(text), Cycle: qBool(onFirst(v).Period != 0), Tail: qBool(onFirst(v[frBody-48:]).Period != 0), Dup4: pgDuplicates(v, 4), Longest: riPhrase(v)[2], Near: qBool(frNear(v))}
	for i := 3; i < len(v); i++ {
		g.Prompt4 += qBool(strings.Contains(prompt, string(v[i-3:i+1])))
	}
	return g
}

func frTeacher(m *model, c pixelCodec, a []symbol) (stats [5]frScore) {
	d := decoder(m, c)
	h, entries := recallStart(d, a[:frOpen])
	var history outputHistory
	f := &tape{eval: true}
	prompt := pgText(c, a[:frOpen])
	tail := []rune(pgText(c, a[frOpen:]))
	for i, y := range a[frOpen:] {
		logits := f.linear(m.emb, h).x[256:]
		last := []rune(prompt)[frOpen-1]
		if i > 0 {
			last = tail[i-1]
		}
		pair := strings.Contains(prompt, string([]rune{last, tail[i]}))
		han := pair && unicode.Is(unicode.Han, last) && unicode.Is(unicode.Han, tail[i])
		same := i >= 4 && strings.Contains(string(tail[:i]), string(tail[i-3:i+1]))
		included := [5]bool{true, i < 32, pair, han, same}
		for j, use := range included {
			stats[j].N += qBool(use)
		}
		gold := y[0] - 256
		for k, mix := range []float64{0, .06} {
			p, e := recallDistribution(logits, h.x, entries, mix, 12)
			mustWiki(e)
			for j := k; j < 4; j += 2 {
				if j >= 2 {
					history.discount(p)
				}
				hit := qBool(slices.Index(p, slices.Max(p)) == gold)
				loss := -math.Log2(p[gold])
				if !(loss >= -1e-9 && loss < 1e6) {
					panic("teacher loss")
				}
				for l, use := range included {
					if use {
						stats[l].Hits[j] += hit
						stats[l].Bits[j] += loss
					}
				}
			}
		}
		history.push(gold)
		if i+1 < frBody {
			h = d.push(y)
		}
	}
	return
}
func frVerify(t *testing.T, x frResult, rows [][]symbol, c pixelCodec) {
	text := pgCSV(t, frRoot+x.Name+"-local.csv", 9)
	if len(text) != 2*frN || len(rows) != len(text) || len(x.Rows) != len(text) || x.Manifest != frInput {
		t.Fatal("wrong count or manifest")
	}
	for i, line := range text {
		prompt := pgText(c, rows[i][:frOpen])
		gold := pgText(c, rows[i][frOpen:])
		r := x.Rows[i]
		if line[0] != pgDocs[i/frN] || qInt(line[1]) != i%frN || line[2] != prompt || line[8] != gold || r.Digest != ulDigest(prompt+gold) {
			t.Fatal("alignment", i)
		}
		for j, s := range line[3:] {
			if frClassify(prompt, s) != r.Out[j] {
				t.Fatal("output mismatch", i, j)
			}
		}
		// Three previous letters and another matching position are needed.
		if !slices.Equal([]rune(line[3])[:4], []rune(line[5])[:4]) || !slices.Equal([]rune(line[4])[:4], []rune(line[6])[:4]) {
			t.Fatal("unexpected early change")
		}
	}
}
func frEval(t *testing.T, base string, seed int) {
	start := time.Now()
	m, c, w := ncWeights(t, base, seed)
	key := pgName(base, seed)
	rows := frRows(t, c)
	path := frRoot + key
	if _, e := os.Stat(path + "-eval.json"); e == nil {
		var prev frResult
		pgJSON(path+"-eval.json", &prev)
		if prev.Weight != w || prev.Name != key {
			t.Fatal("weights")
		}
		frVerify(t, prev, rows, c)
		fmt.Println("checked", key)
		return
	} else if !os.IsNotExist(e) {
		t.Fatal(e)
	}
	v := frResult{Name: key, Weight: w, Manifest: frInput, Rows: make([]frSample, len(rows))}
	raw := make([][]string, len(rows))
	old := pixelSampling{k: 1, penalty: 1}
	for doc := range pgDocs {
		pgParallel(frN, func(i int) {
			i += doc * frN
			a := rows[i]
			prompt := pgText(c, a[:frOpen])
			r := &v.Rows[i]
			r.Digest = ulDigest(pgText(c, a))
			r.Teacher = frTeacher(m, c, a)
			raw[i] = []string{pgDocs[doc], fmt.Sprint(i % frN), prompt}
			for j := range frModes {
				var text string
				switch j {
				case 4:
					text = old.continueText(m, c, prompt, 42, frBody, false, true)
				case 5:
					text = pgText(c, a[frOpen:])
				default:
					mix := []float64{0, .06}[j%2]
					var e error
					text, e = produceRecall(m, c, prompt, frBody, mix, 12, j >= 2)
					mustWiki(e)
				}
				raw[i] = append(raw[i], text)
				r.Out[j] = frClassify(prompt, text)
			}
		})
		var repeats, cycles [6]int
		for _, r := range v.Rows[doc*frN : (doc+1)*frN] {
			for j, g := range r.Out {
				repeats[j] += qBool(g.Longest >= 12)
				cycles[j] += g.Cycle
			}
		}
		fmt.Printf("%s %s %s repeated=%v cycles=%v/%d %.1fs\n", time.Now().Format(time.RFC3339), key, pgDocs[doc], repeats, cycles, frN, time.Since(start).Seconds())
	}
	var b bytes.Buffer
	out := csv.NewWriter(&b)
	mustWiki(out.Write(append([]string{"source", "index", "opening"}, frModes...)))
	mustWiki(out.WriteAll(raw))
	mustWiki(os.WriteFile(path+"-local.csv", b.Bytes(), 0600))
	frVerify(t, v, rows, c)
	for _, i := range []int{0, frN} {
		a := mpRoot
		if base == "Calm" {
			a = stRoot
		}
		plain, e := PixelText(a+key, raw[i][2], frBody)
		if e != nil || plain != raw[i][3] {
			t.Fatal("Raw CLI", i, e)
		}
		mix, e := PixelDampedText(a+key, raw[i][2], frBody, .06, 12)
		if e != nil || mix != raw[i][6] {
			t.Fatal("Mix CLI", i, e)
		}
	}
	mustWiki(saveJSON(path+"-eval.json", v))
}
func TestOutputRepeatEval(t *testing.T) {
	k := os.Getenv("FR_EVAL")
	if k == "" {
		t.Skip("FR_EVAL=42,77,123")
	}
	t.Chdir("../..")
	bases := frBases
	if v := os.Getenv("FR_BASE"); v != "" {
		bases = strings.Split(v, ",")
	}
	for _, seed := range ulSeed(k) {
		for _, base := range bases {
			if !slices.Contains(frBases, base) {
				t.Fatal("base")
			}
			frEval(t, base, seed)
		}
	}
}
func TestOutputRepeatNear(t *testing.T) {
	s := []rune("いろはにほへとちりぬるを")
	for _, q := range []struct {
		x  string
		ok bool
	}{
		{strings.Repeat("あ", 23), false}, {strings.Repeat("あ", 24), true},
		{string(s) + "いろはにほへとちりぬる。", true},
		{string(s) + "いつはにほへとちりぬる。", false},
		{"さ" + string(s) + "に" + string(s) + "と", true},
	} {
		if frNear([]rune(q.x)) != q.ok {
			t.Fatal(q.x)
		}
	}
}

// Cross-check the production decoder against the original cache
// experiment on development text, before opening the held-out results.
func TestOutputRepeatParity(t *testing.T) {
	if os.Getenv("FR_PARITY") != "1" {
		t.Skip("FR_PARITY=1")
	}
	t.Chdir("../..")
	m, c, _ := ncWeights(t, "Base", 42)
	frRows(t, c)
	dev := ncRows(t, c, "dev")
	worst := 0.
	for _, start := range []int{0, 64} {
		x := slices.Concat(dev[start], dev[start+1], dev[start+2])[:frOpen+frBody]
		// Force a long repeated span as well as natural, unrepeated passages.
		copy(x[104:132], x[60:88])
		ref := frTeacher(m, c, x)
		opened := x[:frOpen]
		d, mem := ncStart(m, c, opened)
		var bits [4]float64
		var hits [4]int
		for i, y := range x[frOpen:] {
			key, z := ncQuery(d, x[i+frOpen-1])
			base := ncProbabilities(z, 256)
			penalties := map[int]int{}
			for j := 3; j < i; j++ {
				for n := 3; n <= min(j, 6); n++ {
					if slices.Equal(x[frOpen+j-n:frOpen+j], x[frOpen+i-n:frOpen+i]) {
						id := x[frOpen+j][0]
						penalties[id] = max(penalties[id], 1<<(n-3))
					}
				}
			}
			for k := range 4 {
				p := slices.Clone(base)
				if k%2 == 1 {
					scales := mem.weights(key, 12)
					for j := range p {
						p[j] *= .94
					}
					for j, s := range mem {
						p[s.id] += .06 * scales[j]
					}
				}
				if k >= 2 {
					for id, pen := range penalties {
						p[id] /= math.Pow(2, float64(pen))
					}
				}
				total := 0.
				for _, v := range p {
					total += v
				}
				hits[k] += qBool(slices.Index(p, slices.Max(p)) == y[0])
				bits[k] -= math.Log2(p[y[0]] / total)
			}
		}
		for k := range bits {
			worst = max(worst, math.Abs(bits[k]-ref[0].Bits[k]))
		}
		if hits != ref[0].Hits || worst > 1e-7 || ref[4].N < 25 {
			t.Fatal("teacher mismatch", hits, ref[0], worst, ref[4])
		}
		out, e := produceRecall(m, c, pgText(c, opened), 64, .06, 12, false)
		if e != nil || ncContinue(m, c, opened, ncMix{.06, 12}, false) != out {
			t.Fatal("cache parity")
		}
	}
	fmt.Printf("two sources x 128 labels x four modes, max total error %.9g bits\n", worst)
}
