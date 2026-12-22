//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	lrRoot    = "build/long-repetition/"
	lrArchive = "experiments/2026-12-22-long-repetition/"
)

func lrBank(t *testing.T) *mpBank {
	b := mpPrior(t)
	apInputs(t)
	if pgHash(t, mpRoot+"data.sha256") != mpDigest {
		t.Fatal("prose")
	}
	manifest, e := os.ReadFile(mpRoot + "data.sha256")
	mustWiki(e)
	for _, part := range []string{"test", "reserve", "New"} {
		for i, d := range pgDocs {
			path := mpRoot + d + "-" + part + ".jsonl"
			if !strings.Contains(string(manifest), pgHash(t, path)+"  "+path+"\n") {
				t.Fatal(path)
			}
			rnRead(path, func(v namesExcerpt) {
				b.seen.add(v.Text, true)
				if i == 0 {
					b.oldWiki[v.Source] = true
				} else if part != "New" {
					b.previousBook[b.byID[v.Source]] = true
				}
			})
		}
	}
	n := 0
	rnRead(apRoot+"natural.jsonl", func(v namesExcerpt) {
		b.seen.add(v.Text, true)
		if n < 128 {
			b.oldWiki[v.Source] = true
		} else {
			b.previousBook[b.byID[v.Source]] = true
		}
		n++
	})
	if n != 256 {
		t.Fatal("position set")
	}
	return b
}

func TestLongRepetitionData(t *testing.T) {
	if os.Getenv("LONG_REP_DATA") != "1" {
		t.Skip("LONG_REP_DATA=1")
	}
	t.Chdir("../..")
	mustWiki(os.MkdirAll(lrRoot, 0755))
	c, b := pgCodec(t), lrBank(t)
	articles, books, writers := mpEligible(t, b, c)
	var data bytes.Buffer
	enc := json.NewEncoder(&data)
	var audit, files strings.Builder
	fmt.Fprintln(&audit, "source,index,id,offset,window_sha256")
	old := 0
	for _, author := range writers[:4] {
		old += qBool(b.previousBook[author])
	}
	docs := [2]map[string]bool{{}, {}}
	for j, d := range pgDocs {
		for i := range 128 {
			w := writers[i%4]
			for {
				var v namesExcerpt
				if j == 0 {
					if len(articles) == 0 {
						t.Fatal("empty wiki")
					}
					v, articles = articles[0], articles[1:]
					if b.oldWiki[v.Source] {
						t.Fatal("article")
					}
				} else {
					if len(books[w]) == 0 {
						t.Fatal("writer")
					}
					v, books[w] = books[w][0], books[w][1:]
					if b.authors[w] || b.byID[v.Source] != w {
						t.Fatal("author")
					}
				}
				if b.seen.add(v.Text, false) {
					continue
				}
				seq := c.encode(v.Text)
				if len(seq) != 65 || slices.ContainsFunc(seq, func(x symbol) bool { return x[0] < 256 }) || pgText(c, seq) != v.Text {
					t.Fatal("text")
				}
				if j == 0 {
					b.oldWiki[v.Source] = true
				}
				docs[j][v.Source] = true
				b.seen.add(v.Text, true)
				mustWiki(enc.Encode(v))
				fmt.Fprintf(&audit, "%s,%d,%s,%d,%s\n", d, i, v.Source, v.Offset, ulDigest(v.Text))
				break
			}
		}
	}
	if len(docs[0]) != 128 {
		t.Fatal("duplicate wiki")
	}
	write := func(p string, v []byte) {
		if x, e := os.ReadFile(lrRoot + p); e == nil && !bytes.Equal(x, v) {
			t.Fatal("changed", p)
		} else if e != nil && !os.IsNotExist(e) {
			t.Fatal(e)
		}
		mustWiki(os.WriteFile(lrRoot+p, v, 0600))
		fmt.Fprintf(&files, "%x  %s%s\n", sha256.Sum256(v), lrRoot, p)
	}
	write("openings.jsonl", data.Bytes())
	write("sources.csv", []byte(audit.String()))
	manifest := []byte(files.String())
	write("data.sha256", manifest)
	fmt.Printf("wiki=%d book=%d authors=4 shared_authors=%d inputs=256\n%s", len(docs[0]), len(docs[1]), old, files.String())
}

const lrInput = "ea953e3a48cf021c073282f8ab6e913be1416393aea3a3a2276db37366769511"

type lrRow struct {
	Prompt, Output string
	First          onPoint
	Fate           string
	EndPeriod      int
	Parts          [4]rsText
}
type lrRun struct {
	Name, Weight, Input string
	Trigrams            int
	Rows                []lrRow
}

var lrIntervals = [4][2]int{{0, 48}, {40, 88}, {80, 128}, {0, 128}}

func lrFate(a []rune, p onPoint) (string, int) {
	n, _ := pgPeriod(a)
	if p.Period == 0 {
		if n > 0 {
			panic("unseen cycle")
		}
		return "none", 0
	}
	if p.Finish+p.Extra == len(a) {
		if n == 0 {
			panic("no ending")
		}
		return "persisted", n
	}
	if n == 0 {
		return "ended", 0
	}
	if n == p.Period && phraseKey(a[p.Start-1:p.Start-1+n]) == phraseKey(a[len(a)-n:]) {
		return "returned", n
	}
	return "different", n
}

func lrInspect(tri rsTri, prompt, output string) lrRow {
	a := []rune(output)
	if len(a) != 128 || len([]rune(prompt)) != 16 {
		panic("output length")
	}
	x := lrRow{Prompt: ulDigest(prompt), Output: ulDigest(output), First: onFirst(a)}
	x.Fate, x.EndPeriod = lrFate(a, x.First)
	for i, span := range lrIntervals {
		v := a[span[0]:span[1]]
		if len(v) == 48 {
			x.Parts[i] = tri.counters(v)
			continue
		}
		seen := map[rune]bool{}
		trained := 0
		for j, r := range v {
			seen[r] = true
			if j >= 2 {
				trained += qBool(tri[[3]rune(v[j-2:j+1])])
			}
		}
		x.Parts[i] = rsText{pgDuplicates(v, 2), pgDuplicates(v, 4), pgDuplicates(v, 8), len(seen), trained, qBool(x.First.Period != 0)}
	}
	return x
}
func lrValidate(t *testing.T, r lrRun, key string) {
	if r.Name != key || len(r.Weight) != 64 || r.Input != lrInput || len(r.Rows) != 256 || r.Trigrams < 1 {
		t.Fatal(key)
	}
	for _, x := range r.Rows {
		p := x.First
		if len(x.Prompt) != 64 || len(x.Output) != 64 || p.Finish < 0 || p.Finish+p.Extra > 128 || x.EndPeriod < 0 || x.EndPeriod > 16 || p.Period < 0 || p.Period > 16 || p.Extra < 0 || (p.Finish == 0) != (p == (onPoint{})) || p.Period > 0 && (p.Start < 1 || p.Start+p.Period != p.Repeat || p.Finish+1-p.Start != max(6, p.Period*3)) {
			t.Fatal("first", key)
		}
		if !slices.Contains([]string{"none", "ended", "returned", "different", "persisted"}, x.Fate) || (x.Fate == "none") != (p.Period == 0) || (x.Fate == "persisted") != (p.Finish+p.Extra == 128) || (x.Fate == "ended" || x.Fate == "none") != (x.EndPeriod == 0) || x.Parts[0].Event != qBool(p.Finish > 0 && p.Finish <= 48) || x.Parts[3].Event != qBool(p.Finish > 0) || (x.EndPeriod > 0 && x.Parts[2].Event != 1) {
			t.Fatal("cycle", key)
		}
		for i, z := range x.Parts {
			n := lrIntervals[i][1] - lrIntervals[i][0]
			if z.Dup2 < 0 || z.Dup2 > n-2 || z.Dup4 < 0 || z.Dup4 > n-4 || z.Dup8 < 0 || z.Dup8 > n-8 || z.Distinct < 1 || z.Distinct > n || z.Trained3 < 0 || z.Trained3 > n-2 || z.Event < 0 || z.Event > x.Parts[3].Event {
				t.Fatal("metrics", key)
			}
		}
	}
}
func lrGet(t *testing.T, dir, key string) lrRun {
	var r lrRun
	pgJSON(dir+key+"-eval.json", &r)
	lrValidate(t, r, key)
	return r
}
func lrEval(t *testing.T, m *model, c pixelCodec, tri rsTri, prompts []string, name, weight string) {
	stem := lrRoot + name
	if _, e := os.Stat(stem + "-eval.json"); e == nil {
		safe := lrGet(t, lrRoot, name)
		local := pgCSV(t, stem+"-local.csv", 4)
		if safe.Weight != weight || safe.Trigrams != len(tri) || len(local) != 256 {
			t.Fatal("model")
		}
		for i, row := range local {
			if row[0] != pgDocs[i/128] || qInt(row[1]) != i%128 || row[2] != prompts[i] || lrInspect(tri, row[2], row[3]) != safe.Rows[i] {
				t.Fatal("cache", i)
			}
		}
		fmt.Println("checked", name)
		return
	} else if !os.IsNotExist(e) {
		t.Fatal(e)
	}
	start := time.Now()
	r := lrRun{name, weight, lrInput, len(tri), make([]lrRow, 256)}
	out := make([]string, 256)
	pgParallel(256, func(i int) {
		id := uint32(1101 + i)
		out[i] = pgSelectors[0].generate(m, c, prompts[i], id, 128)
		if !strings.HasPrefix(out[i], pgSelectors[0].generate(m, c, prompts[i], id, 48)) {
			panic("prefix changed")
		}
		r.Rows[i] = lrInspect(tri, prompts[i], out[i])
	})
	lrValidate(t, r, name)
	var raw strings.Builder
	w := csv.NewWriter(&raw)
	mustWiki(w.Write([]string{"source", "index", "prompt", "output"}))
	var counts [4]int
	for i, q := range r.Rows {
		mustWiki(w.Write([]string{pgDocs[i/128], fmt.Sprint(i % 128), prompts[i], out[i]}))
		for j, c := range q.Parts {
			counts[j] += c.Event
		}
	}
	w.Flush()
	mustWiki(w.Error())
	mustWiki(os.WriteFile(stem+"-local.csv", []byte(raw.String()), 0600))
	mustWiki(saveJSON(stem+"-eval.json", r))
	fmt.Printf("%s %s first/middle/last/all %v /256 %.2fs\n", time.Now().Format(time.RFC3339), name, counts, time.Since(start).Seconds())
}

func TestLongRepetitionEval(t *testing.T) {
	k := os.Getenv("LONG_REP_EVAL")
	if k == "" {
		t.Skip("LONG_REP_EVAL=42,77,123")
	}
	t.Chdir("../..")
	if pgHash(t, lrRoot+"openings.jsonl") != lrInput {
		t.Fatal("input")
	}
	var prompts []string
	seen := map[string]bool{}
	rnRead(lrRoot+"openings.jsonl", func(v namesExcerpt) {
		p := string([]rune(v.Text)[:16])
		if seen[p] {
			t.Fatal("duplicate opening")
		}
		seen[p] = true
		prompts = append(prompts, p)
	})
	if len(prompts) != 256 {
		t.Fatal("rows")
	}
	tri := rsIndex(t)
	for _, s := range ulSeed(k) {
		for _, arm := range ulArms {
			m, c, w := ulLoad(t, arm, s)
			lrEval(t, m, c, tri, prompts, pgName(arm, s), w)
		}
	}
}
func TestLongRepetitionIntervals(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"猫は猫は猫は猫", "persisted"},
		{"猫は猫は猫は川", "ended"},
		{"猫は猫は猫は川猫は猫は猫は", "returned"},
		{"猫は猫は猫は川は猫は猫は猫", "returned"},
		{"猫は猫は猫は川犬が犬が犬が", "different"},
		{"。。。。。。", "persisted"},
		{"。。。。。", "none"},
	} {
		a := []rune(c.text)
		if got, _ := lrFate(a, onFirst(a)); got != c.want {
			t.Fatal(c, got)
		}
	}
	var fresh []rune
	for i := range 128 {
		fresh = append(fresh, rune(0x4e00+i))
	}
	for _, k := range []int{0, 41, 42, 43, 74, 75, 78, 80, 122} {
		v := slices.Clone(fresh)
		copy(v[k:], []rune("いぬいぬいぬ"))
		z := lrInspect(rsTri{}, string(fresh[:16]), string(v))
		if z.First.Finish != k+6 {
			t.Fatal("boundary", z)
		}
		for j, iv := range lrIntervals {
			if z.Parts[j].Event != qBool(k >= iv[0] && k+6 <= iv[1]) {
				t.Fatal(k, j)
			}
		}
	}
}
