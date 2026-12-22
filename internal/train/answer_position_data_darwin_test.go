//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func apOrder(seed int) []crGroup {
	var order []crGroup
	for j := range 4 {
		order = append(order, crOrder(seed+100000*(j+1))...)
	}
	return order
}

func apBatches(pool [2][][]symbol, seed int) ([][][]symbol, [][][]symbol) {
	rng := rand.New(rand.NewPCG(202612222, uint64(seed)))
	normal, starts := make([][][]symbol, apSteps), make([][][]symbol, apSteps/256)
	for _, docs := range pool {
		ix := rng.Perm(len(docs))
		for j, k := range ix[:apSteps*3] {
			normal[j/3] = append(normal[j/3], docs[k])
		}
		for j, k := range ix[apSteps*3 : apSteps*3+apSteps/2] {
			starts[j/128] = append(starts[j/128], docs[k][:16:16])
		}
	}
	return normal, starts
}
func apMaterial(t *testing.T, c pixelCodec) ([]byte, string) {
	b := mpPrior(t)
	if pgHash(t, mpRoot+"data.sha256") != mpDigest {
		t.Fatal("data")
	}
	for _, part := range []string{"test", "reserve", "New"} {
		for j, d := range pgDocs {
			path := mpRoot + d + "-" + part + ".jsonl"
			db, e := os.ReadFile(mpRoot + "data.sha256")
			mustWiki(e)
			if !strings.Contains(string(db), pgHash(t, path)+"  "+path+"\n") {
				t.Fatal("source mismatch")
			}
			rnRead(path, func(v namesExcerpt) {
				b.seen.add(v.Text, true)
				if j == 0 {
					b.oldWiki[v.Source] = true
				} else if part != "New" {
					b.previousBook[b.byID[v.Source]] = true
				}
			})
		}
	}
	articles, books, writers := mpEligible(t, b, c)
	var data bytes.Buffer
	enc := json.NewEncoder(&data)
	docs := [2]map[string]bool{{}, {}}
	old := 0
	for _, w := range writers[:4] {
		old += qBool(b.previousBook[w])
	}
	for j := range 2 {
		for i := range 128 {
			w := writers[i%4]
			for {
				var v namesExcerpt
				if j == 0 {
					if len(articles) == 0 {
						t.Fatal("no articles")
					}
					v = articles[0]
					articles = articles[1:]
					if b.oldWiki[v.Source] {
						t.Fatal("article reuse")
					}
				} else {
					if len(books[w]) == 0 {
						t.Fatal("short writer")
					}
					v = books[w][0]
					books[w] = books[w][1:]
					if b.authors[b.byID[v.Source]] || b.byID[v.Source] != w {
						t.Fatal("writer overlap")
					}
				}
				if b.seen.add(v.Text, false) {
					continue
				}
				b.seen.add(v.Text, true)
				if j == 0 {
					b.oldWiki[v.Source] = true
				}
				docs[j][v.Source] = true
				mustWiki(enc.Encode(v))
				break
			}
		}
	}
	return data.Bytes(), fmt.Sprintf("wiki_articles,book_documents,authors,authors_shared_with_previous_probes,windows,labels\n%d,%d,4,%d,256,16384\n", len(docs[0]), len(docs[1]), old)
}

func apPositionAudit(t *testing.T, c pixelCodec, rows []crGroup) int {
	count := 0
	for _, h := range rows {
		a, labels, ctx := apTargets(c, h, true)
		for j, seq := range a {
			if len(seq) > 65 || pgText(c, seq[:ctx[j]]) != h.prompt(j) {
				t.Fatal("prompt")
			}
			fact := strings.TrimSuffix(h.prompt(j), h.Gap+h.Ask[j%2])
			pos := utf8.RuneCountInString(strings.Split(fact, h.answer(j))[0])
			if pos != apPosition(h, j) {
				t.Fatal("name absent from fact")
			}
			for i, id := range labels[j] {
				code := id[0] / apStride
				switch {
				case i < ctx[j]:
					if code != 0 || id != seq[i] {
						t.Fatal("masked")
					}
				case i == len(seq)-1:
					if code != 1 || id[0]%apStride != c.ids['。'] {
						t.Fatal("punctuation")
					}
				default:
					if code-2 != pos+i-ctx[j] || id[0]%apStride != seq[i][0] || seq[code-2] != seq[i] {
						t.Fatal("character target")
					}
					count++
				}
			}
		}
	}
	return count
}
func TestAnswerPositionData(t *testing.T) {
	if os.Getenv("POINT_DATA") != "1" {
		t.Skip("POINT_DATA=1")
	}
	t.Chdir("../..")
	mustWiki(os.MkdirAll(apRoot, 0755))
	c := pgCodec(t)
	crValidate(t, c)
	var sums, order strings.Builder
	keep := func(name string, data []byte) {
		path := apRoot + name
		if b, e := os.ReadFile(path); e == nil && !bytes.Equal(data, b) {
			t.Fatal("frozen", name)
		} else if e != nil && !os.IsNotExist(e) {
			t.Fatal(e)
		}
		mustWiki(os.WriteFile(path, data, 0600))
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(data), path)
	}
	pool := pgRead(t, c, "train")
	fmt.Fprintln(&order, "seed,examples,answer_characters_excluding_period,natural_sha256,prompts_sha256,questions_sha256")
	for _, s := range pgSeeds {
		normal, open := apBatches(pool, s)
		q := apOrder(s)
		n := apPositionAudit(t, c, q)
		if len(q) != 4096 || n != 28672 {
			t.Fatal("training coverage", n)
		}
		for block := range 16 {
			if len(open[block]) != 256 || slices.ContainsFunc(normal[block*256:block*256+256], func(r [][]symbol) bool { return len(r) != 6 }) {
				t.Fatal("batch")
			}
		}
		fmt.Fprintf(&order, "%d,%d,%d,%s,%s,%s\n", s, len(q), n, pgOrderHash(normal), pgOrderHash(open), crHash(q))
	}
	trial := crMaterial("reserve")
	fmt.Println("reserve pointers", apPositionAudit(t, c, trial), "hash", crHash(trial))
	fresh, stats := apMaterial(t, c)
	keep("natural.jsonl", fresh)
	keep("sources.csv", []byte(stats))
	keep("orders.csv", []byte(order.String()))
	manifest := []byte(sums.String())
	keep("data.sha256", manifest)
	fmt.Println(stats, order.String(), string(manifest))
}
