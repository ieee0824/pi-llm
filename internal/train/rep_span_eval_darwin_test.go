//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"encoding/csv"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const rsInputDigest = "4db79937ab7d77371df3ed48f26eb468797075b9851850d0276f3cbf56c420e1"

func rsInputs(t *testing.T, c pixelCodec) [][]symbol {
	path := rsRoot + "fresh.jsonl"
	if pgHash(t, path) != rsInputDigest {
		t.Fatal("wrong input")
	}
	var rows [][]symbol
	rnRead(path, func(v namesExcerpt) {
		z := c.encode(v.Text)
		if len(z) != 65 || slices.ContainsFunc(z, func(x symbol) bool { return x[0] < 256 }) {
			t.Fatal("input")
		}
		rows = append(rows, z)
	})
	if len(rows) != 256 {
		t.Fatal("count")
	}
	return rows
}

type rsTri map[[3]rune]bool

func rsIndex(t *testing.T) rsTri {
	out := rsTri{}
	for _, d := range pgDocs {
		path := pgPath(d, "train")
		h, err := os.ReadFile(pgRoot + "data.sha256")
		mustWiki(err)
		if pgHash(t, pgRoot+"data.sha256") != pgDigest || !strings.Contains(string(h), pgHash(t, path)) {
			t.Fatal("training index")
		}
		rnRead(path, func(v namesExcerpt) {
			a := []rune(v.Text)
			for j := 0; j+3 <= len(a); j++ {
				out[[3]rune(a[j:j+3])] = true
			}
		})
	}
	return out
}

type rsText struct{ Dup2, Dup4, Dup8, Distinct, Trained3, Event int }

func (tri rsTri) counters(chars []rune) rsText {
	if len(chars) != 48 {
		panic("generation length")
	}
	seen := map[rune]bool{}
	count := 0
	for j, ch := range chars {
		seen[ch] = true
		if j >= 2 {
			count += qBool(tri[[3]rune(chars[j-2:j+1])])
		}
	}
	return rsText{pgDuplicates(chars, 2), pgDuplicates(chars, 4), pgDuplicates(chars, 8), len(seen), count, qBool(onFirst(chars).Period != 0)}
}

type rsResult struct {
	Name, Weight, Input string
	Trigrams            int
	Cases               []ulCase
	Output, Truth       []rsText
}

func rsModel(t *testing.T, arm string, seed int) (*model, pixelCodec, string) {
	if slices.Contains(ulArms, arm) {
		return ulLoad(t, arm, seed)
	}
	name := pgName(arm, seed)
	r := rsLoadRun(t, rsRoot, name)
	m, c, e := loadPixel(rsRoot + name)
	mustWiki(e)
	if r.Weight != pgHash(t, rsRoot+name+".safetensors") || m.count() != 999492 || m.query != queryValue || c.Loop != "W2" || c.Alphabet != pgCodec(t).Alphabet {
		t.Fatal(name)
	}
	return m, c, r.Weight
}
func rsRead(t *testing.T, root, name string) rsResult {
	var v rsResult
	pgJSON(root+name+"-eval.json", &v)
	if v.Name != name || len(v.Weight) != 64 || len(v.Cases) != 256 || len(v.Output) != 256 || len(v.Truth) != 256 || v.Trigrams == 0 || v.Input != rsInputDigest {
		t.Fatal("results", name)
	}
	return v
}
func rsEval(t *testing.T, rows [][]symbol, tri rsTri, m *model, c pixelCodec, name, weight string) {
	if _, e := os.Stat(rsRoot + name + "-eval.json"); e == nil {
		v := rsRead(t, rsRoot, name)
		if v.Weight != weight || v.Trigrams != len(tri) {
			t.Fatal("cached model", name)
		}
		for i, x := range rows {
			if v.Cases[i].Window != ulDigest(pgText(c, x)) || v.Truth[i] != tri.counters([]rune(pgText(c, x[16:64]))) {
				t.Fatal("changed data")
			}
		}
		fmt.Println("checked", name)
		return
	}
	start := time.Now()
	v := rsResult{name, weight, rsInputDigest, len(tri), make([]ulCase, len(rows)), make([]rsText, len(rows)), make([]rsText, len(rows))}
	out := make([]string, len(rows))
	pgParallel(len(rows), func(i int) {
		v.Cases[i], out[i] = ulPredict(m, c, rows, i)
		v.Output[i] = tri.counters([]rune(out[i]))
		v.Truth[i] = tri.counters([]rune(pgText(c, rows[i][16:64])))
	})
	var log strings.Builder
	w := csv.NewWriter(&log)
	mustWiki(w.Write([]string{"source", "row", "opening", "completion", "dup4"}))
	var all ulRates
	for i, r := range v.Cases {
		prompt := pgText(c, rows[i][:16])
		if i%64 == 0 && pgSelectors[0].generate(m, c, prompt, 1101, 48) != out[i] {
			t.Fatal("greedy disagreement", name, i)
		}
		mustWiki(w.Write([]string{pgDocs[i/128], fmt.Sprint(i % 128), prompt, out[i], fmt.Sprint(r.Dup4)}))
		all.add(r)
	}
	w.Flush()
	mustWiki(w.Error())
	mustWiki(os.WriteFile(rsRoot+name+"-local.csv", []byte(log.String()), 0644))
	mustWiki(saveJSON(rsRoot+name+"-eval.json", v))
	fmt.Printf("%s %s %d/11520 dup4 %d/256 events %.6f bpc %d/16384 correct %.1fs\n", time.Now().Format(time.RFC3339), name, all.dup4, all.any, all.natural.bpc(), all.natural.Hits, time.Since(start).Seconds())
}

func TestRepSpanEval(t *testing.T) {
	key := os.Getenv("SPAN_EVAL")
	if key == "" {
		t.Skip("SPAN_EVAL=42,77,123")
	}
	t.Chdir("../..")
	inputs := rsInputs(t, pgCodec(t))
	index := rsIndex(t)
	arms := append(slices.Clone(ulArms), rsNew...)
	if subset := os.Getenv("SPAN_ARMS"); subset != "" {
		arms = strings.Split(subset, ",")
	}
	for _, seed := range ulSeed(key) {
		for _, arm := range arms {
			if !slices.Contains(ulArms, arm) && !slices.Contains(rsNew, arm) {
				t.Fatal("arm", arm)
			}
			m, c, h := rsModel(t, arm, seed)
			rsEval(t, inputs, index, m, c, pgName(arm, seed), h)
		}
	}
}
func TestRepSpanCounts(t *testing.T) {
	z := (rsTri{{'ね', 'こ', 'は'}: true}).counters([]rune(strings.Repeat("ねこは。", 12)))
	if z != (rsText{43, 41, 37, 4, 12, 1}) {
		t.Fatal(z)
	}
}
