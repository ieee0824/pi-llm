//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

type stCompletion struct {
	Prefix               int // Last correct stage of the six cumulative checks.
	Runes, Stops, Period int
	Hash                 string
}
type stSample struct {
	Hash, PromptHash, ForcedHash                 string
	Bits                                         float64
	Hits, AllEvent, TailEvent, AllDup4, TailDup4 int
	Leak, OpeningLoop                            bool
}
type stSister struct {
	Item                int
	Sister, Younger, So float64
	Output              string
}
type stEval struct {
	Name, Weight, Gate, Input string
	Cases                     [][4]stCompletion
	Ordinary                  []stSample
	Sisters                   []stSister
}

// Only the input, the decoder and a fixed stopping rule are visible.
// For continuations: two stops or 32 runes, whichever comes first.
func stProduce(m *model, c pixelCodec, coef []float64, prompt string, count int, two bool) string {
	seq := c.encode(prompt)
	d := decoder(m, c)
	for _, s := range seq[:len(seq)-1] {
		d.push(s)
	}
	var out strings.Builder
	stops := 0
	for range count {
		j := len(seq) - 1
		var id int
		if coef == nil {
			id = 256 + namesTop(namesLogits(d, seq[j])[256:])
		} else {
			x := d.copyStep(seq[j], seq[:j], coef, 256)
			id = x.best()
			if id < 256 {
				panic("unknown output")
			}
		}
		out.WriteRune(c.letters[id-256])
		if id == c.ids['。'] {
			stops++
		}
		if two && stops == 2 {
			break
		}
		seq = append(seq, symbol{id, -1, -1, -1})
	}
	return out.String()
}
func stShort(s string) string {
	z := strings.SplitN(s, "。", 3)
	if len(z) == 3 {
		return z[0] + "。" + z[1] + "。"
	}
	return s
}
func stGrade(h stScene, k int, s string) stCompletion {
	a, b := h.order(k)
	x, y := h.sentences(k)
	r := stCompletion{Runes: len([]rune(s)), Stops: strings.Count(s, "。"), Period: onFirst([]rune(s)).Period, Hash: ulDigest(s)}
	// Prefixes are nested. The final step requires literal equality.
	for _, p := range []string{a, a + "は" + b, a + "は" + b + "に" + h.Item, x, x + b} {
		if !strings.HasPrefix(s, p) {
			return r
		}
		r.Prefix++
	}
	if s == x+y {
		r.Prefix++
	}
	return r
}

func stLeak(s string) bool {
	r := []rune(s)
	if len(r) >= 8 && r[2] == 'は' && r[5] == 'に' && r[7] == 'を' {
		return true
	}
	for _, v := range []string{"を返した。", "を返すように言った。", "はそれを受け取った。", "はうなずいた。"} {
		if strings.Contains(s, v) {
			return true
		}
	}
	return false
}

func stOrdinary(m *model, c pixelCodec, coef []float64, text string) (stSample, [2]string) {
	z := stSample{PromptHash: ulDigest(text)}
	seq := c.encode(text)
	if len(seq) != 65 {
		panic("window")
	}
	if coef == nil {
		v := pgPredict(m, c, seq)
		for j, x := range v.B {
			z.Bits += x
			z.Hits += qBool(v.OK[j])
		}
	} else {
		d := decoder(m, c)
		for j, s := range seq[:64] {
			v := d.copyStep(s, seq[:j], coef, 0)
			gold := seq[j+1][0]
			z.Hits += qBool(v.best() == gold)
			z.Bits -= math.Log2(v.mixed[gold])
		}
	}
	opening := string([]rune(text)[:16])
	long := stProduce(m, c, coef, opening, 128, false)
	forced := stProduce(m, c, coef, opening+"。その時、", 32, false)
	z.Hash, z.ForcedHash = ulDigest(long), ulDigest(forced)
	a := []rune(long)
	z.AllEvent = qBool(onFirst(a).Period != 0)
	z.TailEvent = qBool(onFirst(a[80:]).Period != 0)
	z.AllDup4 = pgDuplicates(a, 4)
	z.TailDup4 = pgDuplicates(a[80:], 4)
	z.Leak = stLeak(forced)
	z.OpeningLoop = strings.HasPrefix(forced, "その時、")
	return z, [2]string{long, forced}
}

func stExamples(m *model, c pixelCodec, coef []float64) []stSister {
	h := stScene{"sisters", qPair{"姉", "妹"}, "傘", "", 0, 0}
	var result []stSister
	for j := range 8 {
		prompt := h.prompt(j % 4)
		if j >= 4 {
			h.Form = (j - 4) / 2
			prompt = h.fact(j%2*2) + "その時、"
		}
		d := decoder(m, c)
		q := c.encode(prompt)
		for _, z := range q[:len(q)-1] {
			d.push(z)
		}
		last := q[len(q)-1]
		var p [3]float64
		letters := [3]rune{'姉', '妹', 'そ'}
		if coef == nil {
			scores := namesLogits(d, last)[256:]
			for k, r := range letters {
				p[k] = math.Exp2(-namesLoss(scores, c.ids[r]-256))
			}
		} else {
			x := d.copyStep(last, q[:len(q)-1], coef, 256)
			for k, r := range letters {
				p[k] = x.mixed[c.ids[r]]
			}
		}
		result = append(result, stSister{j, p[0], p[1], p[2], stProduce(m, c, coef, prompt, 32, true)})
	}
	return result
}

func stLoadEval(t *testing.T, path, arm string, seed int) stEval {
	k := pgName(arm, seed)
	var v stEval
	pgJSON(path+k+"-eval.json", &v)
	needsStory := slices.Contains(stAnswerArms, arm)
	if v.Name != k || v.Input != stManifest || len(v.Weight) != 64 || len(v.Ordinary) != 256 || len(v.Sisters) != 8 || len(v.Cases) != qBool(needsStory)*len(stKinds)*192 {
		t.Fatal("wrong file", k)
	}
	if arm == "Relay" {
		f := stFitRead(t, path, seed)
		if f.Weight != v.Weight || f.Gate != v.Gate {
			t.Fatal("gate", k)
		}
	} else if v.Gate != "" {
		t.Fatal("unexpected gate", k)
	}
	for i, row := range v.Cases {
		for _, x := range row {
			if x.Prefix < 0 || x.Prefix > 6 || x.Runes <= 0 || x.Runes > 32 || x.Stops < 0 || x.Stops > 2 || x.Stops < 2 && x.Runes != 32 || x.Period < 0 || x.Period > 16 || len(x.Hash) != 64 || x.Prefix == 6 && x.Stops != 2 {
				t.Fatal("completion", k, i)
			}
		}
	}
	for i, x := range v.Ordinary {
		if len(x.Hash) != 64 || len(x.PromptHash) != 64 || len(x.ForcedHash) != 64 || !finite(x.Bits) || x.Bits <= 0 || x.Hits < 0 || x.Hits > 64 ||
			x.TailEvent < 0 || x.AllEvent < x.TailEvent || x.AllEvent > 1 || x.TailDup4 < 0 || x.TailDup4 > 44 || x.AllDup4 < x.TailDup4 || x.AllDup4 > 124 {
			t.Fatal("ordinary", k, i)
		}
	}
	for j, x := range v.Sisters {
		if x.Item != j || !finite(x.So+x.Sister+x.Younger) || min(x.So, x.Sister, x.Younger) < 0 || x.So+x.Sister+x.Younger > 1.000001 || len(x.Output) == 0 || len([]rune(x.Output)) > 32 {
			t.Fatal("controls", k, j)
		}
	}
	return v
}

func stAssess(t *testing.T, arm string, seed int) {
	key := pgName(arm, seed)
	prefix := stRoot + key
	m, c, w := stModel(t, arm, seed)
	if _, e := os.Stat(prefix + "-eval.json"); e == nil {
		if stLoadEval(t, stRoot, arm, seed).Weight != w {
			t.Fatal("wrong weight", key)
		}
		fmt.Println("checked", key)
		return
	} else if !os.IsNotExist(e) {
		t.Fatal(e)
	}
	start := time.Now()
	r := stEval{Name: key, Weight: w, Input: stManifest}
	var coeff []float64
	if arm == "Relay" {
		g, f := stReadGate(t, seed)
		r.Gate = f.Gate
		coeff = g.Coefficients
	}
	cli := func(prompt string, n int) string {
		if arm == "Relay" {
			text, e := PixelCopyText(stRoot+pgName("Locate", seed), prefix+"-gate.json", prompt, n)
			mustWiki(e)
			return text
		}
		path := prefix
		if arm == "New" {
			path = mpRoot + key
		}
		text, e := PixelText(path, prompt, n)
		mustWiki(e)
		return text
	}
	if slices.Contains(stAnswerArms, arm) {
		test := stTests()
		r.Cases = make([][4]stCompletion, len(test))
		replies := make([][4]string, len(test))
		var raw strings.Builder
		dst := csv.NewWriter(&raw)
		mustWiki(dst.Write([]string{"kind", "scene", "row", "prompt", "target", "generated", "prefix"}))
		for j, kind := range stKinds {
			pgParallel(192, func(i int) {
				i += j * 192
				h := test[i]
				for k := range 4 {
					out := stProduce(m, c, coeff, h.prompt(k), 32, true)
					replies[i][k] = out
					r.Cases[i][k] = stGrade(h, k, out)
				}
			})
			hits, complete := 0, 0
			for i := j * 192; i < j*192+192; i++ {
				h := test[i]
				if i%192 == 0 && stShort(cli(h.prompt(0), 32)) != replies[i][0] {
					t.Fatal("CLI story", key, i)
				}
				n := 0
				for k, s := range replies[i] {
					n += qBool(r.Cases[i][k].Prefix == 6)
					mustWiki(dst.Write([]string{kind, fmt.Sprint(i), fmt.Sprint(k), h.prompt(k), h.answer(k), s, fmt.Sprint(r.Cases[i][k].Prefix)}))
				}
				hits += n
				complete += qBool(n == 4)
			}
			fmt.Printf("%s %s %s exact=%d/768 all=%d/192 %.1fs\n", time.Now().Format(time.RFC3339), key, kind, hits, complete, time.Since(start).Seconds())
		}
		dst.Flush()
		mustWiki(dst.Error())
		mustWiki(os.WriteFile(prefix+"-stories-local.csv", []byte(raw.String()), 0600))
	}
	var prompts []string
	rnRead(stRoot+"natural.jsonl", func(v namesExcerpt) { prompts = append(prompts, v.Text) })
	r.Ordinary = make([]stSample, len(prompts))
	out := make([][2]string, len(prompts))
	pgParallel(len(prompts), func(i int) { r.Ordinary[i], out[i] = stOrdinary(m, c, coeff, prompts[i]) })
	var words strings.Builder
	dst := csv.NewWriter(&words)
	mustWiki(dst.Write([]string{"source", "row", "opening", "completion", "forced"}))
	count, leaks, dups, bits := 0, 0, 0, 0.
	for i, x := range prompts {
		opening := string([]rune(x)[:16])
		if i%128 == 0 && (out[i][0] != cli(opening, 128) || out[i][1] != cli(opening+"。その時、", 32)) {
			t.Fatal("CLI prose", key, i)
		}
		z := r.Ordinary[i]
		count += z.AllEvent
		leaks += qBool(z.Leak)
		dups += z.AllDup4
		bits += z.Bits
		mustWiki(dst.Write([]string{pgDocs[i/128], fmt.Sprint(i % 128), opening, out[i][0], out[i][1]}))
	}
	dst.Flush()
	mustWiki(dst.Error())
	mustWiki(os.WriteFile(prefix+"-local.csv", []byte(words.String()), 0600))
	r.Sisters = stExamples(m, c, coeff)
	mustWiki(saveJSON(prefix+"-eval.json", r))
	stLoadEval(t, stRoot, arm, seed)
	fmt.Printf("%s %s natural events=%d/256 dup4=%d/32000 leak=%d/256 bpc=%.6f %.1fs\n", time.Now().Format(time.RFC3339), key, count, dups, leaks, bits/16384, time.Since(start).Seconds())
}

func TestReturnStoryEval(t *testing.T) {
	key := os.Getenv("ST_EVAL")
	if key == "" {
		t.Skip("ST_EVAL=42,77,123")
	}
	t.Chdir("../..")
	stInputs(t)
	arms := stTextArms
	if k := os.Getenv("ST_ARMS"); k != "" {
		arms = strings.Split(k, ",")
	}
	for _, seed := range ulSeed(key) {
		for _, a := range arms {
			if !slices.Contains(stTextArms, a) {
				t.Fatal("arm", a)
			}
			stAssess(t, a, seed)
		}
	}
}
func TestReturnStoryGrade(t *testing.T) {
	h := stScene{"K", qPair{"康太", "剛彦"}, "傘", "", 0, 0}
	a, b := h.sentences(0)
	for j, s := range []string{"康太は", "剛彦は見た。", "剛彦は康太に本を", "剛彦は康太に傘を貸した。", a + "剛彦は", a + "康太は帰った。", a + b} {
		if stGrade(h, 0, s).Prefix != j {
			t.Fatal(j, s)
		}
	}
	if stShort(a+b+"その後、") != a+b || stShort("その時、") != "その時、" {
		t.Fatal("stop")
	}
	if !stLeak(a+b) || !stLeak("剛彦は康太に傘を貸した。") || stLeak("雨が降って来たので、私は傘を広げた。") {
		t.Fatal("story trigger")
	}
}

func TestReturnStoryTrace(t *testing.T) {
	if os.Getenv("ST_TRACE") != "1" {
		t.Skip("ST_TRACE=1")
	}
	t.Chdir("../..")
	stInputs(t)
	m, c, _ := pgChecked(t, pgName("Target", 42))
	pool := mpRead(t, c, "New")
	rows, _ := stBatches(pool, 42)
	scenes, plain := stOrder(42)[:2], cxNatural(rows)[:2]
	got := stFitData(m, c, scenes, plain)
	total := 0
	for s, h := range scenes {
		a, b, n := stTargets(c, h, true)
		for i, seq := range a {
			d := decoder(m, c)
			for j, z := range seq[:len(seq)-1] {
				v := d.push(z)
				if j+1 < n[i] {
					continue
				}
				if !slices.Equal(v.x, got[total].h) || got[total].role != 2-qBool(b[i][j+1][0] >= apStride*2) {
					t.Fatal("training label", total)
				}
				total++
			}
			out := stProduce(m, c, nil, h.prompt(i), 32, true)
			v, e := pixelChars(m, c, h.prompt(i), 32)
			mustWiki(e)
			if stShort(v) != out {
				t.Fatal("parity", s, i)
			}
		}
	}
	if total != 200 || len(got) != 328 {
		t.Fatal("training size")
	}
	for _, v := range got[total:] {
		if v.role != 0 {
			t.Fatal("normal gate")
		}
	}
	var off [97]float64
	off[96] = -1000
	x, a := stOrdinary(m, c, nil, pgText(c, plain[0]))
	y, b := stOrdinary(m, c, off[:], pgText(c, plain[0]))
	if a != b || math.Abs(x.Bits-y.Bits) > 1e-9 {
		t.Fatal("off")
	}
	x.Bits = y.Bits
	if x != y {
		t.Fatal("prose")
	}
	fmt.Printf("story prompts=8 generated stops and %d gate labels matched; ordinary first 128, forced 32 and next-letter scores matched\n", len(got))
}
