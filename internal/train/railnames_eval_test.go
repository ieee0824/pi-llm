package train

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// Each branch reads the same immutable prefix. Cap the history slices so
// the first append in one branch cannot overwrite another branch's history.
func namesFork(d *pixelDecoder) *pixelDecoder {
	w := *d
	w.cache = slices.Clone(d.cache)
	for i := range w.cache {
		for j := range w.cache[i] {
			for k, h := range w.cache[i][j] {
				w.cache[i][j][k] = slices.Clip(h)
			}
		}
	}
	return &w
}

func namesLogits(d *pixelDecoder, z symbol) []float32 {
	h := d.push(z)
	return d.c.logits(d.m, &tape{eval: true}, h, absent, 0).x
}

func namesTop(x []float32) int {
	i := slices.Index(x, slices.Max(x))
	if i < 0 || !finite(float64(x[i])) {
		panic("invalid logits")
	}
	return i
}

// No candidate, target length, or teacher token enters this function.
// A period ends the answer. The fixed ceiling covers both answer lengths.
func namesGenerate(d *pixelDecoder, logits []float32) string {
	var out strings.Builder
	for i := range 3 {
		id := namesTop(logits)
		out.WriteString(qToken(d.c, id))
		if id == d.c.ids['。'] || i == 2 {
			break
		}
		z := absent
		z[0] = id
		logits = namesLogits(d, z)
	}
	return out.String()
}

func namesLoss(x []float32, id int) float64 {
	peak := slices.Max(x)
	var sum float64
	for _, v := range x {
		sum += math.Exp(float64(v) - float64(peak))
	}
	return (float64(peak) - float64(x[id]) + math.Log(sum)) / math.Ln2
}

type namesRow struct {
	out, second, stop string
	gold, alt         [2]float64
	end               float64
}

func (s namesRow) margin() float64 { return s.alt[0] + s.alt[1] - (s.gold[0] + s.gold[1]) }

// The two alternatives receive their own token history. Even when the
// suffixes match, P(suffix | prompt, first) may differ between them.
func namesPredict(prefix *pixelDecoder, prompt, answer, other string) namesRow {
	d := namesFork(prefix)
	var h vec
	for _, z := range d.c.encode(prompt) {
		h = d.push(z)
	}
	x := d.c.logits(d.m, &tape{eval: true}, h, absent, 0).x
	s := namesRow{out: namesGenerate(namesFork(d), x)}
	for k, a := range []string{answer, other} {
		branch := namesFork(d)
		y := x
		scores := &s.gold
		if k == 1 {
			scores = &s.alt
		}
		tokens := d.c.encode(a)
		if len(tokens) != utf8.RuneCountInString(a) || len(tokens) < 1 || len(tokens) > 2 {
			panic("names must contain one or two in-vocabulary characters")
		}
		for j, z := range tokens {
			if k == 0 && j == 1 {
				s.second = qToken(d.c, namesTop(y))
			}
			scores[j] = namesLoss(y, z[0])
			if k == 0 || j+1 < len(tokens) {
				y = namesLogits(branch, z)
			}
		}
		if k == 0 {
			s.end = namesLoss(y, d.c.ids['。'])
			s.stop = qToken(d.c, namesTop(y))
		}
	}
	return s
}

func namesBundle(m *model, c pixelCodec, g qGroup) [4]namesRow {
	var res [4]namesRow
	for i := 0; i < 4; i += 2 {
		head, _, ok := strings.Cut(g.prompt(i), "。")
		head += "。"
		if !ok || !strings.HasPrefix(g.prompt(i+1), head) {
			panic("not a matched prefix")
		}
		d := decoder(m, c)
		for _, v := range c.encode(head) {
			d.push(v)
		}
		for j := i; j < i+2; j++ {
			res[j] = namesPredict(d, strings.TrimPrefix(g.prompt(j), head), g.answer(j), g.answer(j^1))
		}
	}
	return res
}

func namesScoreGroups(m *model, c pixelCodec, groups []qGroup) [][4]namesRow {
	result := make([][4]namesRow, len(groups))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			for i := range jobs {
				result[i] = namesBundle(m, c, groups[i])
			}
		})
	}
	for j := range groups {
		jobs <- j
	}
	close(jobs)
	wg.Wait()
	return result
}

func namesModelPath(key string) string {
	if key == "Base" {
		return loopRoot + "W2-42-2048"
	}
	if strings.HasPrefix(key, "QVWide-") {
		return qRoot + key + "-3200"
	}
	arm, step, hasStep := strings.Cut(key, "@")
	if !hasStep {
		plan, _, _ := strings.Cut(arm, "-")
		continued := plan == "Long" || plan == "Wiki" || plan == "Book"
		step = strconv.Itoa(namesSteps * (1 + qBool(continued)))
	}
	return fmt.Sprintf("%s%s-%04d", namesRoot, arm, qInt(step))
}

func namesLoad(t *testing.T, key string) (*model, pixelCodec) {
	t.Helper()
	m, c, err := loadPixel(namesModelPath(key))
	if err != nil || c.Mode != "A" || c.Loop != "W2" || len(c.ids) != 4096 {
		t.Fatal("load", key, err)
	}
	if key == "Base" {
		if m.count() != 996612 || m.query != "" {
			t.Fatal("base")
		}
	} else {
		base, bc, err := loadPixel(namesModelPath("Base"))
		if err != nil || m.query != queryValue || c.QueryLoRA != queryValue || m.count() != 999492 || bc.Alphabet != c.Alphabet {
			t.Fatal("unexpected LoRA model", key, err)
		}
		growthFrozen(t, base, m)
	}
	return m, c
}

func namesHeader(w *csv.Writer) {
	mustWiki(w.Write([]string{"group", "row", "answer", "other", "generated", "top_after_gold_first", "top_after_gold_name", "gold_first_bits", "gold_second_bits", "other_first_bits", "other_second_bits", "stop_bits"}))
}

func namesWrite(w *csv.Writer, r qGroup, j int, s namesRow) {
	row := []string{r.id(), strconv.Itoa(j), r.answer(j), r.answer(j ^ 1), s.out, s.second, s.stop}
	for _, v := range []float64{s.gold[0], s.gold[1], s.alt[0], s.alt[1], s.end} {
		row = append(row, strconv.FormatFloat(v, 'f', 9, 64))
	}
	mustWiki(w.Write(row))
}

func namesReadRow(t *testing.T, r qGroup, j int, row []string) namesRow {
	t.Helper()
	if len(row) != 12 || row[0] != r.id() || qInt(row[1]) != j || row[2] != r.answer(j) || row[3] != r.answer(j^1) {
		t.Fatal("score order", r, j, row)
	}
	s := namesRow{row[4], row[5], row[6], [2]float64{qFloat(row[7]), qFloat(row[8])}, [2]float64{qFloat(row[9]), qFloat(row[10])}, qFloat(row[11])}
	a := []rune(row[2])
	if s.out == "" || s.stop == "" || (s.second == "") != (len(a) == 1) || min(s.gold[0], s.gold[1], s.alt[0], s.alt[1], s.end) < 0 {
		t.Fatal("bad row", row)
	}
	if len(a) == 1 && (s.gold[1] != 0 || s.alt[1] != 0) {
		t.Fatal("extra answer score", row)
	}
	if math.Exp2(-s.gold[0]-s.gold[1])+math.Exp2(-s.alt[0]-s.alt[1]) > 1+1e-8 {
		t.Fatal("candidate probabilities exceed one", row)
	}
	if r.Names[0] != r.Names[1] && strings.HasPrefix(row[3], string(a[0])) && s.gold[0] != s.alt[0] {
		t.Fatal("same first letter", row)
	}
	if len(a) == 2 && strings.HasPrefix(s.out, string(a[0])) && !strings.HasPrefix(s.out, string(a[0])+s.second) {
		t.Fatal("inconsistent second", row)
	}
	if strings.HasPrefix(s.out, row[2]) && !strings.HasPrefix(s.out, row[2]+s.stop) {
		t.Fatal("inconsistent stop", row)
	}
	return s
}

func TestRailNamesEval(t *testing.T) {
	list := os.Getenv("RN_EVAL")
	if list == "" {
		t.Skip("RN_EVAL=Base,QVWide-42,Full-42,...")
	}
	t.Chdir("../..")
	part := os.Getenv("RN_PART")
	if !slices.Contains([]string{"dev", "seen", "test", "reserve"}, part) {
		t.Fatal("explicit RN_PART required")
	}
	data := namesPairs()
	for _, key := range strings.Split(list, ",") {
		if (part == "test" || part == "reserve") && strings.Contains(key, "@") {
			t.Fatal("final only")
		}
		m, c := namesLoad(t, key)
		start := time.Now()
		var buf strings.Builder
		w := csv.NewWriter(&buf)
		namesHeader(w)
		for _, kind := range namesKinds {
			groups := data.groups(part, kind)
			if len(groups) == 0 {
				continue
			}
			total, all, full, choice := 0, 0, 0, 0
			for i, g := range namesScoreGroups(m, c, groups) {
				r := groups[i]
				hits := 0
				for j, s := range g {
					namesWrite(w, r, j, s)
					hits += qBool(s.out == r.answer(j)+namesStop)
					full += qBool(strings.HasPrefix(s.out, r.answer(j)))
					choice += qBool(s.margin() > 0)
				}
				total += hits
				all += qBool(hits == 4)
			}
			fmt.Printf("%s %s%s n=%d name=%d exact=%d all=%d/%d choice=%d %.2fs\n", key, part, kind, len(groups)*4, full, total, all, len(groups), choice, time.Since(start).Seconds())
		}
		w.Flush()
		mustWiki(w.Error())
		mustWiki(os.WriteFile(namesRoot+key+"-"+part+"-scores.csv", []byte(buf.String()), 0644))
	}
}

// Independently construct the score from a full, unshared decoder prefix
// and check that the command-line generator, including the delimiter, agrees.
func TestRailNamesDecoder(t *testing.T) {
	key := os.Getenv("RN_DECODER")
	if key == "" {
		t.Skip("RN_DECODER=Full-42")
	}
	t.Chdir("../..")
	m, c := namesLoad(t, key)
	data := namesPairs()
	for _, kind := range namesKinds {
		r := data.groups("dev", kind)[0]
		for j, z := range namesBundle(m, c, r) {
			p, a, b := r.prompt(j), r.answer(j), r.answer(j^1)
			out, _ := decoder(m, c).generate(p, 9, nil)
			if !strings.HasPrefix(string(out), z.out) {
				t.Fatal("generation", p, out, z.out)
			}
			for _, x := range []struct {
				text string
				bits float64
			}{{a, z.gold[0] + z.gold[1]}, {b, z.alt[0] + z.alt[1]}, {a + namesStop, z.gold[0] + z.gold[1] + z.end}} {
				d := decoder(m, c)
				var h vec
				for _, v := range c.encode(p) {
					h = d.push(v)
				}
				var loss float64
				for _, v := range c.encode(x.text) {
					logits := c.logits(m, &tape{}, h, absent, 0)
					l, _ := crossEntropy(logits, v[0])
					loss += l / math.Ln2
					h = d.push(v)
				}
				if math.Abs(loss-x.bits) > .0001 {
					t.Fatal("reference loss", x, loss)
				}
			}
		}
	}
}

// Manual probes use the same decoder, without writing any experiment files.
func TestRailNamesProbe(t *testing.T) {
	key := os.Getenv("RN_PROBE")
	if key == "" {
		t.Skip("RN_PROBE=Full-42 RN_PAIR=太郎,太一")
	}
	t.Chdir("../..")
	m, c := namesLoad(t, key)
	a, b, ok := strings.Cut(os.Getenv("RN_PAIR"), ",")
	if !ok || a == b || utf8.RuneCountInString(a) != utf8.RuneCountInString(b) {
		t.Fatal("異なる二人の名前を同じ文字数で指定してください")
	}
	for _, x := range []string{a, b} {
		if n := utf8.RuneCountInString(x); n < 1 || n > 2 || n != len(c.encode(x)) || strings.ContainsAny(x, "。,") {
			t.Fatal("名前には語彙内の一文字または二文字を使ってください", x)
		}
	}
	for _, rev := range []bool{false, true} {
		r := qGroup{"probe", qPair{a, b}, "本", rev}
		for j, z := range namesBundle(m, c, r) {
			fmt.Printf("%s ➝ %s　正解 %s。　候補 %s %.3f bit / %s %.3f bit\n",
				r.prompt(j), z.out, r.answer(j), r.answer(j), z.gold[0]+z.gold[1], r.answer(j^1), z.alt[0]+z.alt[1])
		}
	}
}
