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

const (
	rsRoot    = "build/repeated-spans/"
	rsArchive = "experiments/2026-12-22-repeated-spans/"
)

// Keep a new article per opening. Book candidates are from writers
// absent from all pruning splits. Avoid the eight writers used for the
// last comparison when the remaining ones have enough passages.
func rsMaterial(t *testing.T, c pixelCodec) (string, string) {
	t.Helper()
	if pgHash(t, pgRoot+"data.sha256") != pgDigest || pgHash(t, ulRoot+"data.sha256") != ulDataHash {
		t.Fatal("source manifests")
	}
	author := map[string]string{}
	for _, path := range []string{originalRoot + "manifest.json", moreRoot + "catalog.json"} {
		for _, v := range readLongManifest(path) {
			author[v.ID] = v.Author
		}
	}
	old, excluded, recent := map[string]bool{}, map[string]bool{}, map[string]bool{}
	remember := func(v namesExcerpt) { old[v.Source] = true }
	var past []string
	for _, part := range pgSubsets {
		rnRead(pgPath("Wiki", part), remember)
		rnRead(pgPath("Book", part), func(v namesExcerpt) { excluded[author[v.Source]] = true })
		for _, s := range pgDocs {
			past = append(past, pgPath(s, part))
		}
	}
	for _, doc := range pgDocs {
		for _, part := range []string{"train", "test"} {
			path := namesTextRoot + doc + "-" + part + ".jsonl"
			past = append(past, path)
			if doc == "Wiki" {
				rnRead(path, remember)
			}
		}
	}
	for _, path := range []string{rnRoot + "find.jsonl", rnRoot + "confirm.jsonl", rnRoot + "patch.jsonl", ulRoot + "test.jsonl", ulRoot + "reserve.jsonl"} {
		i := 0
		past = append(past, path)
		rnRead(path, func(v namesExcerpt) {
			if i < 128 {
				remember(v)
			} else if strings.HasPrefix(path, ulRoot) {
				recent[author[v.Source]] = true
			}
			i++
		})
		if i != 256 {
			t.Fatal("prior passages", path)
		}
	}
	pool := map[string][]namesExcerpt{}
	rng := rand.New(rand.NewPCG(20261222, 77231))
	f, e := os.Open(namesTextRoot + "articles.jsonl")
	mustWiki(e)
	r := bufio.NewScanner(f)
	for r.Scan() {
		var row [2]string
		mustWiki(json.Unmarshal(r.Bytes(), &row))
		id := row[0]
		if old[id] || qInt(id)%20 != 0 {
			continue
		}
		pool["Wiki"] = append(pool["Wiki"], pgWindows(c, rng, []rune(row[1]), id, 0, 1)...)
	}
	mustWiki(r.Err())
	mustWiki(f.Close())
	for _, v := range readLongManifest(moreRoot + "catalog.json") {
		if v.Split == "holdout" && !excluded[v.Author] {
			pool[v.Author] = append(pool[v.Author], pgWindows(c, rng, readLongText(moreRoot, v.ID), v.ID, 0, 0)...)
		}
	}
	ok := map[[16]rune]bool{}
	for _, list := range pool {
		for _, v := range list {
			rnSpans(v.Text, func(k [16]rune) { ok[k] = true })
		}
	}
	deny := func(v namesExcerpt) { rnSpans(v.Text, func(k [16]rune) { delete(ok, k) }) }
	for _, p := range past {
		rnRead(p, deny)
	}
	accept := func(v namesExcerpt) bool {
		valid := true
		rnSpans(v.Text, func(k [16]rune) { valid = valid && ok[k] })
		return valid
	}
	var names []string
	for _, a := range slices.Sorted(maps.Keys(pool)) {
		rows := slices.DeleteFunc(pool[a], func(v namesExcerpt) bool { return !accept(v) })
		rng.Shuffle(len(rows), func(i, j int) { rows[i], rows[j] = rows[j], rows[i] })
		pool[a] = rows
		if a != "Wiki" && len(rows) >= 32 {
			names = append(names, a)
		}
	}
	slices.SortStableFunc(names, func(a, b string) int {
		if recent[a] != recent[b] {
			return qBool(recent[a]) - qBool(recent[b])
		}
		return len(pool[b]) - len(pool[a])
	})
	fmt.Println("eligible articles", len(pool["Wiki"]), "eligible writers", len(names))
	if len(names) < 4 || len(pool["Wiki"]) < 128 {
		t.Fatal("insufficient fresh text")
	}
	var data, stats strings.Builder
	fmt.Fprintln(&stats, "source,passages,documents,authors,shared_with_previous_two_sets,labels,opening_chars,generated_chars")
	for _, doc := range pgDocs {
		ids := map[string]bool{}
		writers := map[string]bool{}
		for i := range 128 {
			src := "Wiki"
			if doc == "Book" {
				src = names[i%4]
			}
			for len(pool[src]) > 0 && !accept(pool[src][0]) {
				pool[src] = pool[src][1:]
			}
			if len(pool[src]) == 0 {
				t.Fatal(doc, "overlaps at", i)
			}
			v := pool[src][0]
			pool[src] = pool[src][1:]
			deny(v)
			if doc == "Wiki" && (old[v.Source] || ids[v.Source]) {
				t.Fatal("article")
			}
			ids[v.Source] = true
			if doc == "Book" {
				if author[v.Source] != src || excluded[src] {
					t.Fatal("wrong writer")
				}
				writers[src] = true
			}
			b, err := json.Marshal(v)
			mustWiki(err)
			fmt.Fprintln(&data, string(b))
		}
		shared := 0
		for k := range writers {
			shared += qBool(recent[k])
		}
		fmt.Fprintf(&stats, "%s,128,%d,%d,%d,8192,16,48\n", doc, len(ids), len(writers), shared)
	}
	return data.String(), stats.String()
}

func TestRepSpanData(t *testing.T) {
	if os.Getenv("SPAN_DATA") != "1" {
		t.Skip("SPAN_DATA=1")
	}
	t.Chdir("../..")
	mustWiki(os.MkdirAll(rsRoot, 0755))
	data, stats := rsMaterial(t, pgCodec(t))
	path := rsRoot + "fresh.jsonl"
	if v, e := os.ReadFile(path); e == nil && string(v) != data {
		t.Fatal("frozen data changed")
	}
	hash := fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(data)), path)
	mustWiki(os.WriteFile(path, []byte(data), 0644))
	mustWiki(os.WriteFile(rsRoot+"data.sha256", []byte(hash), 0644))
	mustWiki(os.WriteFile(rsRoot+"sources.csv", []byte(stats), 0644))
	fmt.Print(stats, hash)
}
