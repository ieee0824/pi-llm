//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
)

const (
	ncRoot     = "build/prompt-cache/"
	ncArchive  = "experiments/2026-12-22-prompt-cache/"
	ncManifest = "0f0ef214cc1f0f8d9fe55821791e4ba8dd6b8435dae534bf00029af93295ee54"
	ncN        = 96
	ncPrefix   = 32
	ncTail     = 32
	ncGen      = 64
)

var ncBases = []string{"Base", "New", "Calm"}

// Extend the article/author/16-character exclusions from the previous
// experiment. Sample fewer articles from the remaining held-out IDs.
func ncCandidates(t *testing.T, c pixelCodec) (*mpBank, []namesExcerpt, map[string][]namesExcerpt, []string) {
	b := stBank(t)
	stInputs(t)
	k := 0
	rnRead(stRoot+"natural.jsonl", func(x namesExcerpt) {
		if b.seen.add(x.Text, true) {
			t.Fatal("overlapping prior story")
		}
		if k < 128 {
			b.oldWiki[x.Source] = true
		} else {
			b.previousBook[b.byID[x.Source]] = true
		}
		k++
	})
	if k != 256 {
		t.Fatal("prior count")
	}
	rng := rand.New(rand.NewPCG(20261222, 227945))
	var articles []namesExcerpt
	f, e := os.Open(namesTextRoot + "articles.jsonl")
	mustWiki(e)
	r := bufio.NewScanner(f)
	for r.Scan() {
		var row [2]string
		mustWiki(json.Unmarshal(r.Bytes(), &row))
		if !b.oldWiki[row[0]] && qInt(row[0])%20 == 0 {
			articles = append(articles, pgWindows(c, rng, []rune(row[1]), row[0], 0, 1)...)
		}
	}
	mustWiki(r.Err())
	mustWiki(f.Close())
	rng.Shuffle(len(articles), func(i, j int) { articles[i], articles[j] = articles[j], articles[i] })
	books := map[string][]namesExcerpt{}
	for _, x := range readLongManifest(moreRoot + "catalog.json") {
		if x.Split == "holdout" && !b.authors[x.Author] {
			books[x.Author] = append(books[x.Author], pgWindows(c, rng, readLongText(moreRoot, x.ID), x.ID, 0, 0)...)
		}
	}
	var writers []string
	for _, a := range slices.Sorted(maps.Keys(books)) {
		rows := slices.DeleteFunc(books[a], func(x namesExcerpt) bool { return b.seen.add(x.Text, false) })
		rng.Shuffle(len(rows), func(i, j int) { rows[i], rows[j] = rows[j], rows[i] })
		books[a] = rows
		if len(rows) >= 32 {
			writers = append(writers, a)
		}
	}
	slices.SortStableFunc(writers, func(a, d string) int {
		if b.previousBook[a] != b.previousBook[d] {
			return qBool(b.previousBook[a]) - qBool(b.previousBook[d])
		}
		return len(books[d]) - len(books[a])
	})
	fmt.Println("eligible", len(articles), len(writers))
	if len(writers) < 4 || len(articles) < ncN {
		t.Fatal("not enough independent inputs")
	}
	return b, articles, books, writers[:4]
}
func ncEncode(t *testing.T, c pixelCodec, s string) []symbol {
	v := c.encode(s)
	if len(v) != 65 || slices.ContainsFunc(v, func(x symbol) bool { return x[0] < 256 }) || pgText(c, v) != s {
		t.Fatal("not 65 dictionary characters")
	}
	return v
}
func TestPromptCacheData(t *testing.T) {
	if os.Getenv("NC_DATA") != "1" {
		t.Skip("NC_DATA=1")
	}
	t.Chdir("../..")
	mustWiki(os.MkdirAll(ncRoot, 0755))
	c := pgCodec(t)
	b, w, books, authors := ncCandidates(t, c)
	var buffer, dev bytes.Buffer
	var sources, manifest strings.Builder
	enc, denc := json.NewEncoder(&buffer), json.NewEncoder(&dev)
	fmt.Fprintln(&sources, "split,source,index,id,offset,window_sha256")
	prior := 0
	for _, a := range authors {
		prior += qBool(b.previousBook[a])
	}
	ids := [2]map[string]bool{{}, {}}
	for j, doc := range pgDocs {
		n := 0
		rnRead(pgPath(doc, "dev"), func(x namesExcerpt) {
			ncEncode(t, c, x.Text)
			if !b.seen.add(x.Text, false) {
				t.Fatal("dev window missing from prior index")
			}
			mustWiki(denc.Encode(x))
			fmt.Fprintf(&sources, "dev,%s,%d,%s,%d,%s\n", doc, n, x.Source, x.Offset, ulDigest(x.Text))
			n++
		})
		if n != 64 {
			t.Fatal("dev count")
		}
		for i := range ncN {
			a := authors[i%4]
			for {
				var x namesExcerpt
				if j == 0 {
					if len(w) == 0 {
						t.Fatal("no wiki")
					}
					x, w = w[0], w[1:]
					if b.oldWiki[x.Source] {
						continue
					}
				} else {
					if len(books[a]) == 0 {
						t.Fatal("no book")
					}
					x, books[a] = books[a][0], books[a][1:]
					if b.byID[x.Source] != a || b.authors[a] {
						t.Fatal("training author")
					}
				}
				if b.seen.add(x.Text, false) {
					continue
				}
				ncEncode(t, c, x.Text)
				b.seen.add(x.Text, true)
				if j == 0 {
					b.oldWiki[x.Source] = true
				}
				ids[j][x.Source] = true
				mustWiki(enc.Encode(x))
				fmt.Fprintf(&sources, "test,%s,%d,%s,%d,%s\n", doc, i, x.Source, x.Offset, ulDigest(x.Text))
				break
			}
		}
	}
	if len(ids[0]) != ncN {
		t.Fatal("wiki reuse")
	}
	write := func(name string, v []byte) {
		path := ncRoot + name
		if old, e := os.ReadFile(path); e == nil && !bytes.Equal(old, v) {
			t.Fatal("data changed", path)
		} else if e != nil && !os.IsNotExist(e) {
			t.Fatal(e)
		}
		mustWiki(os.WriteFile(path, v, 0600))
		fmt.Fprintf(&manifest, "%x  %s\n", sha256.Sum256(v), path)
	}
	write("dev.jsonl", dev.Bytes())
	write("test.jsonl", buffer.Bytes())
	write("sources.csv", []byte(sources.String()))
	raw := []byte(manifest.String())
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != ncManifest {
		t.Fatal("manifest changed")
	}
	write("data.sha256", raw)
	fmt.Println("authors from earlier evaluations", prior, "wiki", len(ids[0]), "books", len(ids[1]))
	fmt.Print(manifest.String())
}
func ncRows(t *testing.T, c pixelCodec, split string) [][]symbol {
	if pgHash(t, ncRoot+"data.sha256") != ncManifest {
		t.Fatal("manifest")
	}
	data, e := os.ReadFile(ncRoot + "data.sha256")
	mustWiki(e)
	for _, p := range []string{"dev.jsonl", "test.jsonl", "sources.csv"} {
		if !strings.Contains(string(data), pgHash(t, ncRoot+p)+"  "+ncRoot+p+"\n") {
			t.Fatal("data changed", p)
		}
	}
	var rows [][]symbol
	rnRead(ncRoot+split+".jsonl", func(x namesExcerpt) { rows = append(rows, ncEncode(t, c, x.Text)) })
	if (split != "test" || len(rows) != 2*ncN) && (split != "dev" || len(rows) != 128) {
		t.Fatal("data size")
	}
	return rows
}
