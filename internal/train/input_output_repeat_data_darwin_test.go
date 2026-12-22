//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode"
)

const (
	frRoot    = "build/input-output-repeat/"
	frArchive = "experiments/2026-12-22-input-output-repeat/"
	frInput   = "40d191197fd128f52e54442e9194989f84dbc05f7d8b8f9bf0119ddc07dfb5c8"
	frN       = 64
	frOpen    = 32
	frBody    = 128
)

// A valid window consists entirely of dictionary characters. Natural
// repetitions *within* one window are allowed, including long quotes.
func frWindows(c pixelCodec, rng *rand.Rand, seen mpIndex, id string, v []rune, limit int) []namesExcerpt {
	const size = frOpen + frBody
	var bad, han, hira int
	adjust := func(r rune, k int) {
		if _, ok := c.ids[r]; !ok || unicode.IsControl(r) {
			bad += k
		}
		if unicode.Is(unicode.Han, r) {
			han += k
		}
		if unicode.Is(unicode.Hiragana, r) {
			hira += k
		}
	}
	var positions []int
	for i, r := range v {
		if i >= size {
			adjust(v[i-size], -1)
		}
		adjust(r, 1)
		if i+1 >= size && bad == 0 && han >= 8 && hira >= 8 {
			positions = append(positions, i+1-size)
		}
	}
	rng.Shuffle(len(positions), func(i, j int) { positions[i], positions[j] = positions[j], positions[i] })
	var out []namesExcerpt
	for _, i := range positions {
		if slices.ContainsFunc(out, func(x namesExcerpt) bool { return i < x.Offset+size && x.Offset < i+size }) {
			continue
		}
		s := string(v[i : i+size])
		if seen.add(s, false) {
			continue
		}
		out = append(out, namesExcerpt{Source: id, Offset: i, Text: s})
		if len(out) == limit {
			break
		}
	}
	return out
}
func TestOutputRepeatData(t *testing.T) {
	if os.Getenv("FR_DATA") != "1" {
		t.Skip("FR_DATA=1")
	}
	t.Chdir("../..")
	c := pgCodec(t)
	b, _, _, _ := ncCandidates(t, c)
	ncRows(t, c, "test")
	n := 0
	rnRead(ncRoot+"test.jsonl", func(x namesExcerpt) {
		if b.seen.add(x.Text, false) {
			t.Fatal("prior prompt cache")
		}
		b.seen.add(x.Text, true)
		if n < ncN {
			b.oldWiki[x.Source] = true
		} else {
			b.previousBook[b.byID[x.Source]] = true
		}
		n++
	})
	if n != 2*ncN {
		t.Fatal("prior prompt count")
	}
	forbidden := map[string]bool{}
	for _, path := range []string{pgPath("Wiki", "train"), mpRoot + "Wiki-New.jsonl", namesTextRoot + "Wiki-train.jsonl"} {
		rnRead(path, func(x namesExcerpt) { forbidden[x.Source] = true })
	}
	rng := rand.New(rand.NewPCG(20261222, 705))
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
	var writers []string
	for a, v := range books {
		if len(v) >= frN/4 {
			writers = append(writers, a)
		}
	}
	slices.Sort(writers)
	for _, a := range writers {
		v := books[a]
		rng.Shuffle(len(v), func(i, j int) { v[i], v[j] = v[j], v[i] })
	}
	slices.SortStableFunc(writers, func(a, d string) int {
		if b.previousBook[a] != b.previousBook[d] {
			return qBool(b.previousBook[a]) - qBool(b.previousBook[d])
		}
		return len(books[d]) - len(books[a])
	})
	rng.Shuffle(len(wiki), func(i, j int) { wiki[i], wiki[j] = wiki[j], wiki[i] })
	slices.SortStableFunc(wiki, func(a, d namesExcerpt) int { return qBool(b.oldWiki[a.Source]) - qBool(b.oldWiki[d.Source]) })
	fmt.Println("eligible articles, authors", len(wiki), len(writers))
	if len(writers) < 4 || len(wiki) < frN {
		t.Fatal("few sources")
	}
	var buf, src bytes.Buffer
	enc := json.NewEncoder(&buf)
	fmt.Fprintln(&src, "source,index,id,offset,prior_eval,window_sha256")
	for j, doc := range pgDocs {
		ids := map[string]bool{}
		prior := 0
		for i := range frN {
			a := writers[i%4]
			for {
				pool := &wiki
				if j > 0 {
					v := books[a]
					pool = &v
				}
				if len(*pool) == 0 {
					t.Fatal("empty", doc, i)
				}
				x := (*pool)[0]
				*pool = (*pool)[1:]
				if j > 0 {
					books[a] = *pool
				}
				if b.seen.add(x.Text, false) {
					continue
				}
				b.seen.add(x.Text, true)
				old := b.oldWiki[x.Source]
				if j == 0 {
					if forbidden[x.Source] || ids[x.Source] || qInt(x.Source)%20 != 0 {
						t.Fatal("article")
					}
				} else {
					if b.authors[a] || b.byID[x.Source] != a {
						t.Fatal("author")
					}
					old = b.previousBook[a]
				}
				prior += qBool(old)
				ids[x.Source] = true
				frEncode(t, c, x.Text)
				mustWiki(enc.Encode(x))
				fmt.Fprintf(&src, "%s,%d,%s,%d,%t,%s\n", doc, i, x.Source, x.Offset, old, ulDigest(x.Text))
				break
			}
		}
		fmt.Println(doc, "ids", len(ids), "prior rows", prior)
	}
	mustWiki(os.MkdirAll(frRoot, 0755))
	var manifest strings.Builder
	for _, v := range []struct {
		name string
		b    []byte
	}{{"test.jsonl", buf.Bytes()}, {"sources.csv", src.Bytes()}} {
		path := frRoot + v.name
		if b, e := os.ReadFile(path); e == nil {
			if !bytes.Equal(b, v.b) {
				t.Fatal("inconsistent", path)
			}
		} else if !os.IsNotExist(e) {
			t.Fatal(e)
		} else {
			mustWiki(os.WriteFile(path, v.b, 0600))
		}
		fmt.Fprintf(&manifest, "%s  %s\n", pgHash(t, path), path)
	}
	fmt.Print(manifest.String())
	fmt.Println("manifest", ulDigest(manifest.String()))
	if ulDigest(manifest.String()) != frInput {
		t.Fatal("manifest")
	}
	mustWiki(os.WriteFile(frRoot+"data.sha256", []byte(manifest.String()), 0600))
}
func frEncode(t *testing.T, c pixelCodec, s string) []symbol {
	a := c.encode(s)
	if len(a) != frOpen+frBody || slices.ContainsFunc(a, func(x symbol) bool { return x[0] < 256 }) || pgText(c, a) != s {
		t.Fatal("bad input")
	}
	return a
}
func frRows(t *testing.T, c pixelCodec) [][]symbol {
	var hashes strings.Builder
	for _, path := range []string{frRoot + "test.jsonl", frRoot + "sources.csv"} {
		fmt.Fprintf(&hashes, "%s  %s\n", pgHash(t, path), path)
	}
	if pgHash(t, frRoot+"data.sha256") != frInput || ulDigest(hashes.String()) != frInput {
		t.Fatal("input mismatch")
	}
	var rows [][]symbol
	rnRead(frRoot+"test.jsonl", func(x namesExcerpt) { rows = append(rows, frEncode(t, c, x.Text)) })
	if len(rows) != 2*frN {
		t.Fatal("input count")
	}
	return rows
}
