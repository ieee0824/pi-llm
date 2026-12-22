//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
)

const (
	soRoot    = "build/repetition-continuations/"
	soArchive = "experiments/2026-12-22-repetition-continuations/"
	soControl = "ある日、"
)

func soSafe(text string) bool {
	a := []rune(text)
	if len(a) < 16 {
		return false
	}
	v := string(a[:16])
	return unicode.In(a[15], unicode.Han, unicode.Hiragana, unicode.Katakana) && !strings.Contains(v, soControl) && !strings.Contains(v, phraseList[0]) && !strings.Contains(v, phraseList[1])
}
func TestRepContinueData(t *testing.T) {
	if os.Getenv("SO_DATA") != "1" {
		t.Skip("SO_DATA=1")
	}
	t.Chdir("../..")
	c := pgCodec(t)
	if pgHash(t, lrRoot+"openings.jsonl") != lrInput {
		t.Fatal("long split")
	}
	for _, w := range []string{soControl, phraseList[0], phraseList[1]} {
		if len(c.encode(w)) != 4 || slices.ContainsFunc(c.encode(w), func(x symbol) bool { return x[0] < 256 }) {
			t.Fatal("encoding", w)
		}
	}
	b := lrBank(t)
	n := 0
	rnRead(lrRoot+"openings.jsonl", func(v namesExcerpt) {
		b.seen.add(v.Text, true)
		if n < 128 {
			b.oldWiki[v.Source] = true
		} else {
			b.previousBook[b.byID[v.Source]] = true
		}
		n++
	})
	if n != 256 {
		t.Fatal("length")
	}
	wiki, books, order := mpEligible(t, b, c)
	chosen := []string{}
	for _, s := range order {
		books[s] = slices.DeleteFunc(books[s], func(v namesExcerpt) bool { return !soSafe(v.Text) })
		if len(books[s]) >= 16 {
			chosen = append(chosen, s)
		}
	}
	if len(chosen) < 4 {
		t.Fatal("authors")
	}
	var out bytes.Buffer
	var ids strings.Builder
	enc := json.NewEncoder(&out)
	fmt.Fprintln(&ids, "doc,id,offset,prompt_sha256")
	docs := [2]map[string]bool{{}, {}}
	shared := 0
	for _, s := range chosen[:4] {
		shared += qBool(b.previousBook[s])
	}
	for j, d := range pgDocs {
		for k := range 64 {
			for {
				w := chosen[k%4]
				var v namesExcerpt
				if j == 0 {
					if len(wiki) == 0 {
						t.Fatal("wiki")
					}
					v, wiki = wiki[0], wiki[1:]
					if b.oldWiki[v.Source] {
						t.Fatal("article")
					}
				} else {
					if len(books[w]) == 0 {
						t.Fatal("book")
					}
					v, books[w] = books[w][0], books[w][1:]
					if b.authors[w] || b.byID[v.Source] != w {
						t.Fatal("writer")
					}
				}
				if !soSafe(v.Text) || b.seen.add(v.Text, false) {
					continue
				}
				b.seen.add(v.Text, true)
				v.Text = string([]rune(v.Text)[:16])
				if len(c.encode(v.Text)) != 16 || pgText(c, c.encode(v.Text)) != v.Text {
					t.Fatal("encoding")
				}
				if j == 0 {
					b.oldWiki[v.Source] = true
				}
				docs[j][v.Source] = true
				fmt.Fprintf(&ids, "%s,%s,%d,%s\n", d, v.Source, v.Offset, ulDigest(v.Text))
				mustWiki(enc.Encode(v))
				break
			}
		}
	}
	if len(docs[0]) != 64 {
		t.Fatal("articles")
	}
	var sums strings.Builder
	keep := func(name string, data []byte) {
		path := soRoot + name
		if b, e := os.ReadFile(path); e == nil && !bytes.Equal(b, data) {
			t.Fatal("changed", path)
		} else if e != nil && !os.IsNotExist(e) {
			t.Fatal(e)
		}
		mustWiki(os.WriteFile(path, data, 0600))
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(data), path)
	}
	keep("prompts.jsonl", out.Bytes())
	keep("sources.csv", []byte(ids.String()))
	for _, s := range pgSeeds {
		path := sbFolder + pgName("Target", s) + "-contexts.csv"
		fmt.Fprintf(&sums, "%s  %s\n", pgHash(t, path), path)
	}
	keep("data.sha256", []byte(sums.String()))
	fmt.Printf("wiki=%d works=%d authors=4 shared=%d\n%s", len(docs[0]), len(docs[1]), shared, sums.String())
}

const soManifest = "ad386984fce4f681c6965d125bdc20c929cc7c27360dc08b657cbceda4aebb5d"

type soForce struct {
	sbProb
	OtherP   float64
	OtherTop int
}
type soPrevious struct {
	Doc, Row, Kind, Offset int
	GoldSo, TopSo, Correct bool
	Prob, Bits             float64
}
type soRun struct {
	Model, Weight, Input string
	Forced               [][2][2]soForce
	Cases                []soPrevious
}

func soAlt(t *testing.T, c pixelCodec, src *pixelDecoder, sep rune, w string) soForce {
	z := soForce{sbProb: sbForce(t, c, rnFork(src), sep, w)}
	fork := rnFork(src)
	seq := c.encode(string(sep) + soControl + w)
	for _, v := range seq[:len(seq)-1] {
		fork.push(v)
	}
	scores := namesLogits(fork, seq[len(seq)-1])[256:]
	id := c.ids['そ'] - 256
	z.OtherP = math.Exp2(-namesLoss(scores, id))
	z.OtherTop = qBool(namesTop(scores) == id)
	return z
}

// Use the same scoring helper as in the earlier punctuation probe.
func soForced(t *testing.T, m *model, c pixelCodec, source string) [2][2]soForce {
	src := decoder(m, c)
	for _, v := range c.encode(source) {
		src.push(v)
	}
	var rows [2][2]soForce
	for j, sep := range []rune{'。', '、'} {
		for k, w := range phraseList[:2] {
			rows[j][k] = soAlt(t, c, src, sep, w)
		}
	}
	return rows
}
func soHistory(m *model, c pixelCodec, training [2][][]symbol, prev []string) soPrevious {
	x := soPrevious{Doc: slices.Index(pgDocs, prev[0]), Row: qInt(prev[1]), Kind: slices.Index(phraseList[:2], prev[2]), Offset: qInt(prev[3])}
	if x.Doc < 0 || x.Kind < 0 {
		panic("context")
	}
	q := training[x.Doc][x.Row]
	n := x.Offset + 4
	if !slices.Equal(q[x.Offset:n], c.encode(prev[2])) || len(q) <= n {
		panic("changed training row")
	}
	d := decoder(m, c)
	for _, z := range q[:n-1] {
		d.push(z)
	}
	logits := namesLogits(d, q[n-1])[256:]
	a, b, id := namesTop(logits), q[n][0]-256, c.ids['そ']-256
	x.GoldSo, x.TopSo, x.Correct = b == id, a == id, a == b
	x.Prob = math.Exp2(-namesLoss(logits, id))
	x.Bits = namesLoss(logits, b)
	return x
}
func soRead(t *testing.T, path, name string) soRun {
	var v soRun
	pgJSON(path+name+"-eval.json", &v)
	if v.Model != name || len(v.Weight) != 64 || v.Input != soManifest || len(v.Cases) != 598 || len(v.Forced) != 128 {
		t.Fatal("score file", name)
	}
	for i, a := range v.Forced {
		for _, z := range a {
			if z[0].P[0] != z[1].P[0] || z[0].Top[0] != z[1].Top[0] {
				t.Fatal("initial", i)
			}
			for _, r := range z {
				if !finite(r.ForcedBits) || r.ForcedBits <= 0 || r.OtherP <= 0 || r.OtherP >= 1 || !finite(r.OtherP) || r.OtherTop < 0 || r.OtherTop > 1 {
					t.Fatal("forced", i)
				}
				for j, p := range r.P {
					if !finite(p) || p <= 0 || p >= 1 || r.Top[j] < 0 || r.Top[j] > 1 {
						t.Fatal("next", i)
					}
				}
			}
		}
	}
	var n, g [2]int
	for _, a := range v.Cases {
		if a.Doc < 0 || a.Doc > 1 || a.Row < 0 || a.Kind < 0 || a.Kind > 1 || !finite(a.Prob+a.Bits) || a.Prob <= 0 || a.Prob > 1 || a.Bits < 0 || a.GoldSo && (a.TopSo != a.Correct || math.Abs(a.Bits+math.Log2(a.Prob)) > 1e-7) {
			t.Fatal("history", a)
		}
		n[a.Kind]++
		g[a.Kind] += qBool(a.GoldSo)
	}
	if n != [2]int{125, 473} || g != [2]int{3, 1} {
		t.Fatal(n, g)
	}
	return v
}
func soValidate(t *testing.T, v soRun, prev [][]string, original bool) {
	if len(prev) != 598 || len(v.Cases) != len(prev) {
		t.Fatal("context count")
	}
	for i, r := range prev {
		x := v.Cases[i]
		if pgDocs[x.Doc] != r[0] || x.Row != qInt(r[1]) || phraseList[x.Kind] != r[2] || x.Offset != qInt(r[3]) || x.GoldSo != (qInt(r[5]) == 1) {
			t.Fatal("different examples", i)
		}
		if original && (x.TopSo != (qInt(r[6]) == 1) || x.Correct != (qInt(r[8]) == 1) || math.Abs(x.Prob-qFloat(r[7])) > 1e-10 || math.Abs(x.Bits-qFloat(r[9])) > 1e-8) {
			t.Fatal("failed to reproduce", i)
		}
	}
}

func TestRepContinueEval(t *testing.T) {
	key := os.Getenv("SO_EVAL")
	if key == "" {
		t.Skip("SO_EVAL=42,77,123")
	}
	t.Chdir("../..")
	file := soRoot + "data.sha256"
	if pgHash(t, file) != soManifest {
		t.Fatal("data")
	}
	b, e := os.ReadFile(file)
	mustWiki(e)
	for _, z := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		digest, path, ok := strings.Cut(z, "  ")
		if !ok || pgHash(t, path) != digest {
			t.Fatal("source", z)
		}
	}
	var prompts []string
	rnRead(soRoot+"prompts.jsonl", func(v namesExcerpt) {
		if !soSafe(v.Text) {
			t.Fatal("input")
		}
		prompts = append(prompts, v.Text)
	})
	if len(prompts) != 128 {
		t.Fatal(len(prompts))
	}
	train := pgRead(t, pgCodec(t), "train")
	for _, seed := range ulSeed(key) {
		prev := pgCSV(t, sbFolder+pgName("Target", seed)+"-contexts.csv", 10)
		if len(prev) != 598 {
			t.Fatal("history")
		}
		for _, a := range ulArms {
			start := time.Now()
			name := pgName(a, seed)
			m, c, weight := ulLoad(t, a, seed)
			path := soRoot + name + "-eval.json"
			if _, e := os.Stat(path); os.IsNotExist(e) {
				r := soRun{name, weight, soManifest, make([][2][2]soForce, len(prompts)), make([]soPrevious, len(prev))}
				pgParallel(len(prompts), func(i int) { r.Forced[i] = soForced(t, m, c, prompts[i]) })
				pgParallel(len(prev), func(i int) { r.Cases[i] = soHistory(m, c, train, prev[i]) })
				soValidate(t, r, prev, a == "Base")
				mustWiki(saveJSON(path, r))
			} else if e != nil {
				t.Fatal(e)
			}
			v := soRead(t, soRoot, name)
			if v.Weight != weight {
				t.Fatal("weight")
			}
			soValidate(t, v, prev, a == "Base")
			var top [2]int
			for _, x := range v.Cases {
				top[x.Kind] += qBool(x.TopSo)
			}
			fmt.Printf("%s %s top-so=%d/125,%d/473 %.1fs\n", time.Now().Format(time.RFC3339), name, top[0], top[1], time.Since(start).Seconds())
		}
	}
}
