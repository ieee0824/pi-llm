//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"testing"
)

const (
	rpRoot    = "build/short-reuse/"
	rpArchive = "experiments/2026-12-22-short-reuse/"
	rpInput   = "2f9b2475a4a25f6359c03f55285407578070d3b14ddc8dbe8abfe2ef920d15de"
	rpN       = 96
)

// The two most recent evaluations are added to the exclusion index.
// All windows and reference passages remain local.
func rpMaterial(t *testing.T, c pixelCodec) []namesExcerpt {
	b, _, _, _ := ncCandidates(t, c)
	ncRows(t, c, "test")
	frRows(t, c)
	for _, p := range []struct {
		path string
		n    int
	}{{ncRoot, ncN}, {frRoot, frN}} {
		idx := 0
		rnRead(p.path+"test.jsonl", func(x namesExcerpt) {
			if b.seen.add(x.Text, false) {
				t.Fatal("duplicate earlier input", p.path, idx)
			}
			b.seen.add(x.Text, true)
			if idx < p.n {
				b.oldWiki[x.Source] = true
			} else {
				b.previousBook[b.byID[x.Source]] = true
			}
			idx++
		})
		if idx != 2*p.n {
			t.Fatal("count", p.path)
		}
	}
	forbidden := map[string]bool{}
	for _, path := range []string{pgPath("Wiki", "train"), mpRoot + "Wiki-New.jsonl", namesTextRoot + "Wiki-train.jsonl"} {
		rnRead(path, func(x namesExcerpt) { forbidden[x.Source] = true })
	}
	rng := rand.New(rand.NewPCG(20261222, 906))
	var wiki []namesExcerpt
	f, e := os.Open(namesTextRoot + "articles.jsonl")
	mustWiki(e)
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 8<<20)
	for sc.Scan() {
		var x [2]string
		mustWiki(json.Unmarshal(sc.Bytes(), &x))
		if qInt(x[0])%20 == 0 && !forbidden[x[0]] {
			wiki = append(wiki, frWindows(c, rng, b.seen, x[0], []rune(x[1]), 1)...)
		}
	}
	mustWiki(sc.Err())
	mustWiki(f.Close())
	books := map[string][]namesExcerpt{}
	for _, x := range readLongManifest(moreRoot + "catalog.json") {
		if x.Split == "holdout" && !b.authors[x.Author] {
			books[x.Author] = append(books[x.Author], frWindows(c, rng, b.seen, x.ID, readLongText(moreRoot, x.ID), 64)...)
		}
	}
	writers := slices.Sorted(maps.Keys(books))
	writers = slices.DeleteFunc(writers, func(a string) bool { return len(books[a]) < rpN/4 })
	slices.SortStableFunc(writers, func(a, d string) int {
		if b.previousBook[a] != b.previousBook[d] {
			return qBool(b.previousBook[a]) - qBool(b.previousBook[d])
		}
		return len(books[d]) - len(books[a])
	})
	fmt.Println("candidates", len(wiki), len(writers))
	if len(wiki) < rpN || len(writers) < 4 {
		t.Fatal("no candidates")
	}
	var rows []namesExcerpt
	selectFrom := func(v []namesExcerpt, limit int) {
		rng.Shuffle(len(v), func(i, j int) { v[i], v[j] = v[j], v[i] })
		for _, x := range v {
			if b.seen.add(x.Text, false) {
				continue
			}
			b.seen.add(x.Text, true)
			rows = append(rows, x)
			limit--
			if limit == 0 {
				return
			}
		}
		t.Fatal("not enough windows")
	}
	selectFrom(wiki, rpN)
	for _, a := range writers[:4] {
		selectFrom(books[a], rpN/4)
	}
	var src, raw bytes.Buffer
	enc := json.NewEncoder(&raw)
	fmt.Fprintln(&src, "source,index,id,offset,prior_eval,window_sha256")
	for doc, source := range pgDocs {
		ids := map[string]bool{}
		old := 0
		for i, x := range rows[doc*rpN : (doc+1)*rpN] {
			prior := b.oldWiki[x.Source]
			if doc == 0 {
				if forbidden[x.Source] || ids[x.Source] || qInt(x.Source)%20 != 0 {
					t.Fatal("article")
				}
			} else {
				author := b.byID[x.Source]
				if b.authors[author] || author != writers[i/(rpN/4)] {
					t.Fatal("book")
				}
				prior = b.previousBook[author]
			}
			ids[x.Source] = true
			old += qBool(prior)
			frEncode(t, c, x.Text)
			mustWiki(enc.Encode(x))
			fmt.Fprintf(&src, "%s,%d,%s,%d,%t,%s\n", source, i, x.Source, x.Offset, prior, ulDigest(x.Text))
		}
		fmt.Println(source, "ids", len(ids), "prior evaluation rows", old)
	}
	mustWiki(os.MkdirAll(rpRoot, 0755))
	for _, p := range []struct {
		name string
		data []byte
	}{{"test.jsonl", raw.Bytes()}, {"sources.csv", src.Bytes()}} {
		path := rpRoot + p.name
		if a, e := os.ReadFile(path); e == nil {
			if !bytes.Equal(a, p.data) {
				t.Fatal("changed", path)
			}
		} else if os.IsNotExist(e) {
			mustWiki(os.WriteFile(path, p.data, 0600))
		} else {
			t.Fatal(e)
		}
	}
	return rows
}
func rpManifest(t *testing.T) string {
	p, q := rpRoot+"test.jsonl", rpRoot+"sources.csv"
	return fmt.Sprintf("%s  %s\n%s  %s\n", pgHash(t, p), p, pgHash(t, q), q)
}
func TestShortReuseData(t *testing.T) {
	if os.Getenv("RP_DATA") != "1" {
		t.Skip("RP_DATA=1")
	}
	t.Chdir("../..")
	rpMaterial(t, pgCodec(t))
	manifest := rpManifest(t)
	fmt.Print(manifest)
	fmt.Println("manifest", ulDigest(manifest))
	if ulDigest(manifest) != rpInput {
		t.Fatal("data")
	}
	mustWiki(os.WriteFile(rpRoot+"data.sha256", []byte(manifest), 0600))
}
func rpRows(t *testing.T, c pixelCodec) [][]symbol {
	if ulDigest(rpManifest(t)) != rpInput || pgHash(t, rpRoot+"data.sha256") != rpInput {
		t.Fatal("changed inputs")
	}
	var rows [][]symbol
	rnRead(rpRoot+"test.jsonl", func(x namesExcerpt) { rows = append(rows, frEncode(t, c, x.Text)) })
	if len(rows) != 2*rpN {
		t.Fatal("material size")
	}
	return rows
}
