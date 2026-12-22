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

const ulRoot = "build/repetition-learning/"
const ulArchive = "experiments/2026-12-21-repetition-learning/"

// The only model that supplies failure cases is trained on the PG
// training set. Keep the new openings out of all earlier probes, too.
func ulData(t *testing.T, c pixelCodec) (map[string]string, string) {
	t.Helper()
	if pgHash(t, pgRoot+"data.sha256") != pgDigest {
		t.Fatal("training manifest")
	}
	old := map[string]bool{}
	known := map[string]string{}
	for _, path := range []string{originalRoot + "manifest.json", moreRoot + "catalog.json"} {
		for _, v := range readLongManifest(path) {
			known[v.ID] = v.Author
		}
	}
	banned := map[string]bool{}
	for _, split := range pgSubsets {
		rnRead(pgPath("Wiki", split), func(v namesExcerpt) { old[v.Source] = true })
		rnRead(pgPath("Book", split), func(v namesExcerpt) { banned[known[v.Source]] = true })
	}
	for _, part := range []string{"find", "confirm", "patch"} {
		i := 0
		rnRead(rnRoot+part+".jsonl", func(v namesExcerpt) {
			if i < 128 {
				old[v.Source] = true
			}
			i++
		})
		if i != 256 {
			t.Fatal("neuron source count")
		}
	}
	rnRead(namesTextRoot+"Wiki-test.jsonl", func(v namesExcerpt) { old[v.Source] = true })
	rng := rand.New(rand.NewPCG(20261221, 591))
	pool := map[string][]namesExcerpt{}
	f, err := os.Open(namesTextRoot + "articles.jsonl")
	mustWiki(err)
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		var r [2]string
		mustWiki(json.Unmarshal(scan.Bytes(), &r))
		if !old[r[0]] && qInt(r[0])%20 == 0 {
			pool["Wiki"] = append(pool["Wiki"], pgWindows(c, rng, []rune(r[1]), r[0], 0, 1)...)
		}
	}
	mustWiki(scan.Err())
	mustWiki(f.Close())
	for _, v := range readLongManifest(moreRoot + "catalog.json") {
		if v.Split == "holdout" && !banned[v.Author] {
			pool[v.Author] = append(pool[v.Author], pgWindows(c, rng, readLongText(moreRoot, v.ID), v.ID, 0, 0)...)
		}
	}
	spans := map[[16]rune]bool{}
	for _, rows := range pool {
		for _, v := range rows {
			rnSpans(v.Text, func(x [16]rune) { spans[x] = true })
		}
	}
	deny := func(v namesExcerpt) { rnSpans(v.Text, func(x [16]rune) { delete(spans, x) }) }
	for _, doc := range pgDocs {
		for _, split := range pgSubsets {
			rnRead(pgPath(doc, split), deny)
		}
		for _, split := range []string{"train", "test"} {
			rnRead(namesTextRoot+doc+"-"+split+".jsonl", deny)
		}
	}
	for _, split := range []string{"find", "confirm", "patch"} {
		rnRead(rnRoot+split+".jsonl", deny)
	}
	clearSpan := func(v namesExcerpt) bool {
		ok := true
		rnSpans(v.Text, func(x [16]rune) {
			if !spans[x] {
				ok = false
			}
		})
		return ok
	}
	var authors []string
	for _, k := range slices.Sorted(maps.Keys(pool)) {
		a := slices.DeleteFunc(pool[k], func(v namesExcerpt) bool { return !clearSpan(v) })
		rng.Shuffle(len(a), func(i, j int) { a[i], a[j] = a[j], a[i] })
		pool[k] = a
		if k != "Wiki" {
			authors = append(authors, k)
		}
	}
	slices.SortStableFunc(authors, func(a, b string) int { return len(pool[b]) - len(pool[a]) })
	if len(authors) < 8 {
		t.Fatal("not enough separate authors", len(authors))
	}
	out := map[string]string{}
	var report strings.Builder
	fmt.Fprintln(&report, "split,source,prompts,documents,authors,labels,opening_chars,completion_chars")
	used := map[string]string{}
	for si, split := range []string{"test", "reserve"} {
		var b strings.Builder
		for _, doc := range pgDocs {
			ids, people := map[string]bool{}, map[string]bool{}
			for i := range 128 {
				k := "Wiki"
				if doc == "Book" {
					k = authors[si+2*(i%4)]
				}
				for len(pool[k]) > 0 && !clearSpan(pool[k][0]) {
					pool[k] = pool[k][1:]
				}
				if len(pool[k]) == 0 {
					t.Fatal("short", doc, split, i)
				}
				v := pool[k][0]
				pool[k] = pool[k][1:]
				deny(v)
				ids[v.Source] = true
				unit := doc + "/" + v.Source
				if doc == "Book" {
					if k != known[v.Source] || banned[k] {
						t.Fatal("author selection")
					}
					unit = doc + "/" + k
					people[k] = true
				} else if old[v.Source] {
					t.Fatal("old article")
				}
				if used[unit] != "" && used[unit] != split {
					t.Fatal("shared group")
				}
				used[unit] = split
				row, e := json.Marshal(v)
				mustWiki(e)
				fmt.Fprintln(&b, string(row))
			}
			if (doc == "Wiki" && len(ids) != 128) || (doc == "Book" && len(people) != 4) {
				t.Fatal("groups", doc)
			}
			fmt.Fprintf(&report, "%s,%s,128,%d,%d,8192,16,48\n", split, doc, len(ids), len(people))
		}
		out[split] = b.String()
	}
	return out, report.String()
}
func TestRepLearnData(t *testing.T) {
	if os.Getenv("LEARN_DATA") != "1" {
		t.Skip("LEARN_DATA=1")
	}
	t.Chdir("../..")
	mustWiki(os.MkdirAll(ulRoot, 0755))
	texts, report := ulData(t, pgCodec(t))
	var manifest strings.Builder
	for _, part := range []string{"test", "reserve"} {
		path := ulRoot + part + ".jsonl"
		b := []byte(texts[part])
		fmt.Fprintf(&manifest, "%x  %s\n", sha256.Sum256(b), path)
		if old, e := os.ReadFile(path); e == nil && string(old) != string(b) {
			t.Fatal("different frozen data", part)
		}
		mustWiki(os.WriteFile(path, b, 0644))
	}
	mustWiki(os.WriteFile(ulRoot+"sources.csv", []byte(report), 0644))
	mustWiki(os.WriteFile(ulRoot+"data.sha256", []byte(manifest.String()), 0644))
	fmt.Print(report, manifest.String())
}
