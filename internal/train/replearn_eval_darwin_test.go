//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

type ulCase struct {
	Source, Index               int
	Window, Output, Loop        string
	Event                       onPoint
	Tail, Dup4                  int
	Full, Reused, Far, Shuffled pgRate
}

func ulDigest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func ulInput(t *testing.T, c pixelCodec, part string) [][]symbol {
	if (part != "test" && part != "reserve") || pgHash(t, ulRoot+"data.sha256") != ulDataHash {
		t.Fatal("split")
	}
	path := ulRoot + part + ".jsonl"
	sums, e := os.ReadFile(ulRoot + "data.sha256")
	mustWiki(e)
	if !strings.Contains(string(sums), pgHash(t, path)+"  "+path+"\n") {
		t.Fatal("wrong data")
	}
	var rows [][]symbol
	rnRead(path, func(v namesExcerpt) {
		z := c.encode(v.Text)
		if len(z) != 65 || slices.ContainsFunc(z, func(s symbol) bool { return s[0] < 256 }) {
			t.Fatal("alphabet")
		}
		rows = append(rows, z)
	})
	if len(rows) != 256 {
		t.Fatal("rows")
	}
	return rows
}

func ulAdd(r *pgRate, p pgPred, j int) { r.N++; r.Hits += qBool(p.OK[j]); r.Bits += p.B[j] }

func ulPredict(m *model, c pixelCodec, rows [][]symbol, index int) (ulCase, string) {
	s := rows[index]
	ref := pgPredict(m, c, s)
	perm := slices.Clone(s)
	src, idx := index/128, index%128
	copy(perm[:24], rows[128*src+(idx+1)%128][:24])
	changed := pgPredict(m, c, perm)
	gen := ulGenerate(m, c, s[:ulPrefix:ulPrefix])
	tail, _ := pgPeriod(gen.text)
	line := string(gen.text)
	u := ulCase{Source: src, Index: idx, Window: ulDigest(pgText(c, s)), Output: ulDigest(line), Event: onFirst(gen.text), Tail: tail, Dup4: pgDuplicates(gen.text, 4)}
	if p := u.Event.Period; p > 0 {
		start := u.Event.Start - 1
		u.Loop = ulDigest(phraseKey(gen.text[start : start+p]))
	}
	seen := map[[2]int]bool{}
	for j := 0; j < 64; j++ {
		pair := [2]int{s[j][0], s[j+1][0]}
		if seen[pair] {
			ulAdd(&u.Reused, ref, j)
		}
		seen[pair] = true
		ulAdd(&u.Full, ref, j)
		if j >= 40 {
			ulAdd(&u.Far, ref, j)
			ulAdd(&u.Shuffled, changed, j)
		}
	}
	return u, line
}

// In the neutral prompt an owner is identified only for the direction
// of the contrast. There is no correct continuation after "その時、".
type ulPair struct {
	Key, Task string
	Text      [2]string
	First     [2]rune
	Neutral   bool
}

func ulPairs() []ulPair {
	out := []ulPair{}
	for _, r := range railPairs() {
		if r.Condition == "gap16" {
			out = append(out, ulPair{r.id(), r.Task, r.Prompt, [2]rune{[]rune(r.End[0])[0], []rune(r.End[1])[0]}, false})
		}
	}
	for i, p := range strings.Fields(people) {
		v := []rune(p)
		item := strings.Fields(railTasks[0].items)[i]
		for j, pat := range []string{"YはXにZを貸した。その時、", "XはYからZを借りた。その時、"} {
			row := ulPair{Key: fmt.Sprintf("loan-%02d-%d", i, j), Task: "貸借", First: [2]rune{v[0], v[1]}, Neutral: true}
			for side := range 2 {
				row.Text[side] = strings.NewReplacer("X", string(v[side]), "Y", string(v[1-side]), "Z", item).Replace(pat)
			}
			out = append(out, row)
		}
	}
	return out
}

type ulContrast struct {
	Key, Task string
	Margin    [2]float64
	TopSo     [2]bool
	PSo       [2]float64
}

func ulProbe(m *model, c pixelCodec, r ulPair) ulContrast {
	out := ulContrast{Key: r.Key, Task: r.Task}
	for i, prompt := range r.Text {
		d := decoder(m, c)
		v := c.encode(prompt)
		for _, z := range v[:len(v)-1] {
			d.push(z)
		}
		logits := namesLogits(d, v[len(v)-1])
		a, b := c.ids[r.First[i]], c.ids[r.First[1-i]]
		out.Margin[i] = (float64(logits[a]) - float64(logits[b])) / math.Ln2
		out.TopSo[i] = namesTop(logits[256:])+256 == c.ids['そ']
		out.PSo[i] = math.Exp2(-namesLoss(logits[256:], c.ids['そ']-256))
	}
	return out
}

func TestRepLearnPairs(t *testing.T) {
	if os.Getenv("LEARN_PAIRS") != "1" {
		t.Skip("LEARN_PAIRS=1")
	}
	t.Chdir("../..")
	c := pgCodec(t)
	pairs := ulPairs()
	if len(pairs) != 288 {
		t.Fatal("pair count", len(pairs))
	}
	n := 0
	seen := map[string]bool{}
	for j, r := range pairs {
		if seen[r.Key] || r.First[0] == r.First[1] || r.Text[0] == r.Text[1] || r.Neutral != (j >= 256) {
			t.Fatal("contrast", r)
		}
		seen[r.Key] = true
		for i, p := range r.Text {
			if c.ids[r.First[i]] < 256 || slices.ContainsFunc(c.encode(p), func(v symbol) bool { return v[0] < 256 }) {
				t.Fatal("unknown", p)
			}
			if r.Neutral && !strings.HasSuffix(p, "その時、") {
				t.Fatal("suffix")
			}
			n = max(n, utf8.RuneCountInString(p))
		}
	}
	if pairs[256].Text[1] != "姉は妹に傘を貸した。その時、" || pairs[257].Text[0] != "姉は妹から傘を借りた。その時、" {
		t.Fatal("recipient orientation")
	}
	t.Log("max prompt chars", n, "contrasts", len(pairs))
}

type ulEvaluation struct {
	Name, Split, Weight string
	Cases               []ulCase
	Pairs               []ulContrast
}

func ulParse(t *testing.T, root, stem string) ulEvaluation {
	var v ulEvaluation
	data, e := os.ReadFile(root + stem + "-eval.json")
	mustWiki(e)
	mustWiki(json.Unmarshal(data, &v))
	if v.Name+"-"+v.Split != stem || len(v.Cases) != 256 || len(v.Pairs) != 288 || len(v.Weight) != 64 {
		t.Fatal("eval", stem)
	}
	return v
}
func ulLoad(t *testing.T, arm string, seed int) (*model, pixelCodec, string) {
	if arm == "Base" {
		m, c, r := pgChecked(t, pgName("Target", seed))
		return m, c, r.WeightHash
	}
	k := pgName(arm, seed)
	r := ulLoadRun(t, ulRoot, k)
	m, c, e := loadPixel(ulRoot + k)
	mustWiki(e)
	if m.count() != 999492 || m.f != 320 || m.query != queryValue || c.Loop != "W2" || c.Alphabet != pgCodec(t).Alphabet || pgHash(t, ulRoot+k+".safetensors") != r.Weight {
		t.Fatal("model", k)
	}
	return m, c, r.Weight
}
func ulEval(t *testing.T, m *model, c pixelCodec, name, split, weight string) ulEvaluation {
	rows := ulInput(t, c, split)
	stem := name + "-" + split
	if _, e := os.Stat(ulRoot + stem + "-eval.json"); e == nil {
		r := ulParse(t, ulRoot, stem)
		if r.Weight != weight {
			t.Fatal("changed weights")
		}
		for i, a := range r.Cases {
			if a.Window != ulDigest(pgText(c, rows[i])) {
				t.Fatal("changed input")
			}
		}
		fmt.Println("checked", stem)
		return r
	}
	start := time.Now()
	pairs := ulPairs()
	r := ulEvaluation{name, split, weight, make([]ulCase, len(rows)), make([]ulContrast, len(pairs))}
	local := make([]string, len(rows))
	pgParallel(len(rows), func(i int) { r.Cases[i], local[i] = ulPredict(m, c, rows, i) })
	pgParallel(len(pairs), func(i int) { r.Pairs[i] = ulProbe(m, c, pairs[i]) })
	var b strings.Builder
	w := csv.NewWriter(&b)
	mustWiki(w.Write([]string{"source", "row", "opening", "completion"}))
	count, terminal, hits := 0, 0, 0
	sum := 0.
	for i, z := range r.Cases {
		if i%64 == 0 {
			other := pgSelectors[0].generate(m, c, pgText(c, rows[i][:ulPrefix]), 1101, ulLength)
			if other != local[i] {
				t.Fatal("greedy mismatch", stem, i)
			}
		}
		mustWiki(w.Write([]string{pgDocs[z.Source], fmt.Sprint(z.Index), pgText(c, rows[i][:ulPrefix]), local[i]}))
		count += qBool(z.Event.Period != 0)
		terminal += qBool(z.Tail != 0)
		hits += z.Full.Hits
		sum += z.Full.Bits
	}
	w.Flush()
	mustWiki(w.Error())
	mustWiki(os.WriteFile(ulRoot+stem+"-local.csv", []byte(b.String()), 0644))
	mustWiki(saveJSON(ulRoot+stem+"-eval.json", r))
	fmt.Printf("%s %s any=%d/256 tail=%d/256 bpc=%.6f hits=%d/16384 in %.1fs\n", time.Now().Format(time.RFC3339), stem, count, terminal, sum/16384, hits, time.Since(start).Seconds())
	return r
}
func TestRepLearnEval(t *testing.T) {
	key := os.Getenv("LEARN_EVAL")
	if key == "" {
		t.Skip("LEARN_EVAL=42,77,123")
	}
	t.Chdir("../..")
	for _, seed := range ulSeed(key) {
		for _, arm := range ulArms {
			m, c, weight := ulLoad(t, arm, seed)
			ulEval(t, m, c, pgName(arm, seed), "test", weight)
		}
	}
}
