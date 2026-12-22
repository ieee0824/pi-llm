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
	rdRoot    = "build/reuse-distance/"
	rdArchive = "experiments/2026-12-22-reuse-distance/"
	rdInput   = "99226f11fca99801b8b01609f26fb04559e60157dabe5c78fbfc7589566bf01a"
	rdN       = 128
)

// Exclude every window and Wikipedia article in the last experiment.
// Alternate sets of authors are equally represented in the new sample.
func rdMaterial(t *testing.T, c pixelCodec) []namesExcerpt {
	b, _, _, _ := ncCandidates(t, c)
	ncRows(t, c, "test")
	frRows(t, c)
	rpRows(t, c)
	prevW, prevA := map[string]bool{}, map[string]bool{}
	for _, p := range []struct {
		path string
		n    int
	}{{ncRoot, ncN}, {frRoot, frN}, {rpRoot, rpN}} {
		idx := 0
		rnRead(p.path+"test.jsonl", func(x namesExcerpt) {
			if b.seen.add(x.Text, false) {
				t.Fatal("duplicate earlier input", p.path, idx)
			}
			b.seen.add(x.Text, true)
			if idx < p.n {
				b.oldWiki[x.Source] = true
				if p.path == rpRoot {
					prevW[x.Source] = true
				}
			} else {
				b.previousBook[b.byID[x.Source]] = true
				if p.path == rpRoot {
					prevA[b.byID[x.Source]] = true
				}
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
	if len(prevW) != rpN || len(prevA) != 4 {
		t.Fatal("previous split")
	}
	rng := rand.New(rand.NewPCG(20261222, 958))
	var wiki []namesExcerpt
	f, e := os.Open(namesTextRoot + "articles.jsonl")
	mustWiki(e)
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 8<<20)
	for sc.Scan() {
		var x [2]string
		mustWiki(json.Unmarshal(sc.Bytes(), &x))
		if qInt(x[0])%20 == 0 && !forbidden[x[0]] && !prevW[x[0]] {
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
	var writers []string
	for _, old := range []bool{true, false} {
		var group []string
		for _, a := range slices.Sorted(maps.Keys(books)) {
			if prevA[a] == old && len(books[a]) >= rdN/8 {
				group = append(group, a)
			}
		}
		slices.SortStableFunc(group, func(a, d string) int { return len(books[d]) - len(books[a]) })
		fmt.Println("same author as last study", old, "candidates", len(group))
		if len(group) < 4 {
			t.Fatal("too few authors", old, len(group))
		}
		writers = append(writers, group[:4]...)
	}
	fmt.Println("candidate articles", len(wiki))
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
	selectFrom(wiki, rdN)
	for _, a := range writers {
		selectFrom(books[a], rdN/8)
	}
	var src, raw bytes.Buffer
	enc := json.NewEncoder(&raw)
	fmt.Fprintln(&src, "source,index,id,offset,prior_eval,window_sha256")
	for doc, source := range pgDocs {
		ids := map[string]bool{}
		old := 0
		for i, x := range rows[doc*rdN : (doc+1)*rdN] {
			prior := b.oldWiki[x.Source]
			if doc == 0 {
				if prevW[x.Source] || forbidden[x.Source] || ids[x.Source] || qInt(x.Source)%20 != 0 {
					t.Fatal("article")
				}
			} else {
				author := b.byID[x.Source]
				if b.authors[author] || author != writers[i/(rdN/8)] || prevA[author] != (i < rdN/2) {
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
	mustWiki(os.MkdirAll(rdRoot, 0755))
	for _, p := range []struct {
		name string
		data []byte
	}{{"test.jsonl", raw.Bytes()}, {"sources.csv", src.Bytes()}} {
		path := rdRoot + p.name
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
func rdManifest(t *testing.T) string {
	p, q := rdRoot+"test.jsonl", rdRoot+"sources.csv"
	return fmt.Sprintf("%s  %s\n%s  %s\n", pgHash(t, p), p, pgHash(t, q), q)
}
func TestReuseDistanceData(t *testing.T) {
	if os.Getenv("RD_DATA") != "1" {
		t.Skip("RD_DATA=1")
	}
	t.Chdir("../..")
	rdMaterial(t, pgCodec(t))
	manifest := rdManifest(t)
	fmt.Print(manifest)
	fmt.Println("manifest", ulDigest(manifest))
	if ulDigest(manifest) != rdInput {
		t.Fatal("data")
	}
	mustWiki(os.WriteFile(rdRoot+"data.sha256", []byte(manifest), 0600))
}
func rdRows(t *testing.T, c pixelCodec) [][]symbol {
	if ulDigest(rdManifest(t)) != rdInput || pgHash(t, rdRoot+"data.sha256") != rdInput {
		t.Fatal("changed inputs")
	}
	var rows [][]symbol
	rnRead(rdRoot+"test.jsonl", func(x namesExcerpt) { rows = append(rows, frEncode(t, c, x.Text)) })
	if len(rows) != 2*rdN {
		t.Fatal("material size")
	}
	return rows
}
