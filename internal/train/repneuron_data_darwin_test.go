//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"bufio"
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

const rnRoot = "build/repetition-neurons/"
const rnArchive = "experiments/2026-12-21-repetition-neurons/"

func rnRead(path string, fn func(namesExcerpt)) {
	f, e := os.Open(path)
	mustWiki(e)
	defer f.Close()
	a := bufio.NewScanner(f)
	for a.Scan() {
		var v namesExcerpt
		mustWiki(json.Unmarshal(a.Bytes(), &v))
		fn(v)
	}
	mustWiki(a.Err())
}

func rnSpans(s string, fn func([16]rune)) {
	v := []rune(s)
	for i := 0; i+16 <= len(v); i++ {
		fn([16]rune(v[i : i+16]))
	}
}

func TestRepNeuronData(t *testing.T) {
	if os.Getenv("NEURON_DATA") != "1" {
		t.Skip("NEURON_DATA=1")
	}
	t.Chdir("../..")
	mustWiki(os.MkdirAll(rnRoot, 0755))
	c := pgCodec(t)
	if pgHash(t, pgRoot+"data.sha256") != pgDigest {
		t.Fatal("source version")
	}
	previous := map[string]bool{}
	for _, p := range []string{"dev", "test", "reserve"} {
		rnRead(pgPath("Wiki", p), func(v namesExcerpt) { previous[v.Source] = true })
	}
	rnRead(namesTextRoot+"Wiki-test.jsonl", func(v namesExcerpt) { previous[v.Source] = true })
	rng := rand.New(rand.NewPCG(812, 20261221))
	pool := map[string][]namesExcerpt{}
	f, e := os.Open(namesTextRoot + "articles.jsonl")
	mustWiki(e)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		var x [2]string
		mustWiki(json.Unmarshal(scanner.Bytes(), &x))
		if !previous[x[0]] && qInt(x[0])%20 == 0 {
			pool["Wiki"] = append(pool["Wiki"], pgWindows(c, rng, []rune(x[1]), x[0], 0, 1)...)
		}
	}
	mustWiki(scanner.Err())
	mustWiki(f.Close())
	author := map[string]string{}
	for _, v := range readLongManifest(moreRoot + "catalog.json") {
		if v.Split != "holdout" {
			continue
		}
		author[v.ID] = v.Author
		pool[v.Author] = append(pool[v.Author], pgWindows(c, rng, readLongText(moreRoot, v.ID), v.ID, 0, 0)...)
	}
	var authors []string
	for _, k := range slices.Sorted(maps.Keys(pool)) {
		v := pool[k]
		rng.Shuffle(len(v), func(i, j int) { v[i], v[j] = v[j], v[i] })
		if k != "Wiki" {
			authors = append(authors, k)
		}
	}
	slices.SortStableFunc(authors, func(a, b string) int { return len(pool[b]) - len(pool[a]) })
	if len(authors) != 12 {
		t.Fatal("authors")
	}
	// Index the small side to exclude matches even against the main
	// experiment's 6.29 million training labels.
	seek := map[[16]rune]bool{}
	for _, rows := range pool {
		for _, v := range rows {
			rnSpans(v.Text, func(x [16]rune) { seek[x] = true })
		}
	}
	reject := func(v namesExcerpt) { rnSpans(v.Text, func(x [16]rune) { delete(seek, x) }) }
	for _, split := range pgSubsets {
		for _, doc := range pgDocs {
			rnRead(pgPath(doc, split), reject)
		}
	}
	rnRead(namesTextRoot+"Book-test.jsonl", reject)
	take := func(k string) namesExcerpt {
		for len(pool[k]) > 0 {
			x := pool[k][0]
			pool[k] = pool[k][1:]
			ok := true
			rnSpans(x.Text, func(g [16]rune) {
				if !seek[g] {
					ok = false
				}
			})
			if ok {
				reject(x)
				return x
			}
		}
		t.Fatalf("missing %s", k)
		return namesExcerpt{}
	}
	var sums, report strings.Builder
	fmt.Fprintln(&report, "split,source,prompts,documents,authors")
	used := map[string]string{}
	for j, split := range []string{"find", "confirm", "patch"} {
		var rows strings.Builder
		for _, doc := range pgDocs {
			ids, people := map[string]bool{}, map[string]bool{}
			for i := range 128 {
				key := doc
				if doc == "Book" {
					key = authors[2*(i%4)+j]
					if split == "patch" {
						key = authors[8+i%4]
					}
				}
				v := take(key)
				id := doc + "/" + v.Source
				ids[id] = true
				if doc == "Book" {
					id = author[v.Source]
					people[id] = true
				}
				if used[id] != "" && used[id] != split {
					t.Fatal("contaminated", id)
				}
				used[id] = split
				b, err := json.Marshal(v)
				mustWiki(err)
				fmt.Fprintln(&rows, string(b))
			}
			fmt.Fprintf(&report, "%s,%s,128,%d,%d\n", split, doc, len(ids), len(people))
		}
		path := rnRoot + split + ".jsonl"
		b := []byte(rows.String())
		mustWiki(os.WriteFile(path, b, 0644))
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(b), path)
	}
	fmt.Print(report.String(), sums.String())
	mustWiki(os.WriteFile(rnRoot+"sources.csv", []byte(report.String()), 0644))
	mustWiki(os.WriteFile(rnRoot+"data.sha256", []byte(sums.String()), 0644))
}
