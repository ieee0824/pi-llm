//go:build darwin && cgo && metal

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
	"unicode"
)

const (
	pgSteps   = 12288
	pgBatches = 16
	pgLength  = 64
	pgHalf    = 4
)

var pgDocs = []string{"Wiki", "Book"}
var pgSubsets = []string{"dev", "test", "reserve", "cal", "train"}

func pgQuantity(split string) int {
	switch split {
	case "dev":
		return 64
	case "test":
		return 512
	case "reserve":
		return 256
	case "cal":
		return 6 * pgBatches * pgHalf
	case "train":
		return pgSteps * pgHalf
	}
	panic("split " + split)
}

// Work in rune offsets, never joining lines from different documents.
// One label is always one character. Keep natural punctuation and numbers.
func pgWindows(c pixelCodec, rng *rand.Rand, v []rune, id string, offset int, limit int) []namesExcerpt {
	var out []namesExcerpt
	if len(v) < pgLength+1 {
		return nil
	}
	start := rng.IntN(min(pgLength+1, len(v)-pgLength))
	for _, j := range rng.Perm((len(v) - start) / (pgLength + 1)) {
		pos := start + j*(pgLength+1)
		a := v[pos : pos+pgLength+1]
		han, hira := 0, 0
		for i, r := range a {
			if _, ok := c.ids[r]; !ok || unicode.IsControl(r) || (i >= 3 && r == a[i-1] && r == a[i-2] && r == a[i-3]) {
				hira = 0
				break
			}
			if unicode.Is(unicode.Hiragana, r) {
				hira++
			}
			if unicode.Is(unicode.Han, r) {
				han++
			}
		}
		if hira >= 5 && han > 0 {
			out = append(out, namesExcerpt{id, offset + pos, string(a)})
			if len(out) == limit {
				break
			}
		}
	}
	return out
}

func pgPool(t *testing.T, c pixelCodec) (map[string][]namesExcerpt, map[string]string, map[string][]string) {
	pool := map[string][]namesExcerpt{}
	prev := map[string]bool{}
	scan := func(path string, read func([]byte)) {
		f, e := os.Open(path)
		mustWiki(e)
		defer f.Close()
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			read(scanner.Bytes())
		}
		mustWiki(scanner.Err())
	}
	scan(namesTextRoot+"Wiki-test.jsonl", func(b []byte) {
		var r namesExcerpt
		mustWiki(json.Unmarshal(b, &r))
		prev[r.Source] = true
	})
	if len(prev) != 512 {
		t.Fatal("old test")
	}
	seen := map[string]bool{}
	rng := rand.New(rand.NewPCG(20261221, 73))
	scan(namesTextRoot+"articles.jsonl", func(b []byte) {
		var x [2]string
		mustWiki(json.Unmarshal(b, &x))
		id := x[0]
		if seen[id] || qInt(id) <= 0 {
			t.Fatal("bad article", id)
		}
		seen[id] = true
		if prev[id] {
			return
		}
		key, cap := "Wiki-train", 4
		switch qInt(id) % 20 {
		case 0:
			key, cap = "Wiki-held", 1
		case 1:
			key, cap = "Wiki-cal", 1
		}
		pool[key] = append(pool[key], pgWindows(c, rng, []rune(x[1]), id, 0, cap)...)
	})
	if len(seen) != 72632 {
		t.Fatal("wrong shard", len(seen))
	}

	a, b := readLongManifest(originalRoot+"manifest.json"), readLongManifest(moreRoot+"catalog.json")
	original := map[string]bool{}
	for _, r := range a {
		original[r.Author] = true
	}
	sizes := map[string]int{}
	for _, r := range b {
		if r.Split == "train" && !original[r.Author] {
			sizes[r.Author] += r.Chars
		}
	}
	var eligible []string
	for _, author := range slices.Sorted(maps.Keys(sizes)) {
		if sizes[author] >= 30000 {
			eligible = append(eligible, author)
		}
	}
	if len(eligible) < 30 {
		t.Fatal("authors", len(eligible))
	}
	rng = rand.New(rand.NewPCG(20261221, 74))
	rng.Shuffle(len(eligible), func(i, j int) { eligible[i], eligible[j] = eligible[j], eligible[i] })
	split := map[string]string{}
	authors := map[string][]string{"dev": eligible[:4], "test": eligible[4:20], "reserve": eligible[20:28], "cal": eligible[28:30]}
	for k, row := range authors {
		for _, s := range row {
			split[s] = k
		}
	}
	bookAuthor := map[string]string{}
	for j, rows := range [][]longSource{a, b} {
		for _, r := range rows {
			if r.Split != "train" {
				continue
			}
			dir := moreRoot
			if j == 0 {
				dir = originalRoot + "books/"
			}
			v := readLongText(dir, r.ID)
			if bookAuthor[r.ID] != "" || r.Author == "" {
				t.Fatal("book", r.ID)
			}
			bookAuthor[r.ID] = r.Author
			start := 0
			if j == 0 {
				start = r.Start
				v = v[start : start+r.Used]
			}
			key := "Book-train"
			if split[r.Author] != "" {
				key = "author-" + r.Author
			}
			pool[key] = append(pool[key], pgWindows(c, rng, v, r.ID, start, 0)...)
		}
	}
	if len(bookAuthor) != 457 {
		t.Fatal("book count", len(bookAuthor))
	}
	rng = rand.New(rand.NewPCG(20261221, 75))
	for _, k := range slices.Sorted(maps.Keys(pool)) {
		v := pool[k]
		rng.Shuffle(len(v), func(i, j int) { v[i], v[j] = v[j], v[i] })
		if strings.HasPrefix(k, "author-") {
			continue
		}
		t.Log(k, len(v))
	}
	return pool, bookAuthor, authors
}

type pgSpan [17]rune

func pgSpans(v string) []pgSpan {
	a := []rune(v)
	if len(a) != pgLength+1 {
		panic("wrong excerpt")
	}
	out := make([]pgSpan, len(a)-16)
	for j := range out {
		out[j] = pgSpan(a[j : j+17])
	}
	return out
}

func pgHash(t *testing.T, path string) string {
	t.Helper()
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func pgPath(doc, split string) string { return pgRoot + doc + "-" + split + ".jsonl" }
func TestPruneGrowData(t *testing.T) {
	if os.Getenv("PG_DATA") != "1" {
		t.Skip("PG_DATA=1")
	}
	t.Chdir("../..")
	mustWiki(os.MkdirAll(pgRoot, 0755))
	c := pgCodec(t)
	pool, bookAuthor, authors := pgPool(t, c)
	seen := map[pgSpan]bool{}
	texts := map[string]bool{}
	cursor := map[string]int{}
	take := func(key string, train bool) namesExcerpt {
		for cursor[key] < len(pool[key]) {
			v := pool[key][cursor[key]]
			cursor[key]++
			if texts[v.Text] {
				continue
			}
			keys := pgSpans(v.Text)
			if slices.ContainsFunc(keys, func(k pgSpan) bool { return seen[k] }) {
				continue
			}
			if !train {
				for _, k := range keys {
					seen[k] = true
				}
			}
			texts[v.Text] = true
			return v
		}
		t.Fatalf("short pool %s at %d", key, cursor[key])
		return namesExcerpt{}
	}
	var sums, report strings.Builder
	for _, path := range []string{"build/long-ja/final/alphabet.txt", namesTextRoot + "articles.jsonl", namesTextRoot + "Wiki-test.jsonl", originalRoot + "manifest.json", moreRoot + "catalog.json"} {
		fmt.Fprintf(&sums, "%s  %s\n", pgHash(t, path), path)
	}
	used := map[string]string{}
	fmt.Fprintln(&report, "source,split,windows,labels,documents,authors")
	for _, part := range pgSubsets {
		for _, doc := range pgDocs {
			var lines strings.Builder
			ids, names := map[string]bool{}, map[string]bool{}
			n := pgQuantity(part)
			for i := range n {
				key := doc + "-" + part
				if doc == "Book" && part != "train" {
					aa := authors[part]
					key = "author-" + aa[i%len(aa)]
				} else if doc == "Wiki" && part != "train" && part != "cal" {
					key = "Wiki-held"
				}
				v := take(key, part == "train")
				ids[v.Source] = true
				unit := doc + ":" + v.Source
				if doc == "Book" {
					a := bookAuthor[v.Source]
					names[a] = true
					unit = doc + ":" + a
				}
				if used[unit] != "" && used[unit] != part {
					t.Fatal("source overlap", unit)
				}
				used[unit] = part
				b, e := json.Marshal(v)
				mustWiki(e)
				fmt.Fprintln(&lines, string(b))
			}
			if (doc == "Wiki" && part != "train" && len(ids) != n) || (doc == "Book" && part != "train" && len(names) != len(authors[part])) {
				t.Fatal("split sizes")
			}
			path := pgPath(doc, part)
			mustWiki(os.WriteFile(path, []byte(lines.String()), 0644))
			fmt.Fprintf(&sums, "%s  %s\n", pgHash(t, path), path)
			fmt.Fprintf(&report, "%s,%s,%d,%d,%d,%d\n", doc, part, n, n*pgLength, len(ids), len(names))
		}
	}
	fmt.Print(report.String())
	mustWiki(os.WriteFile(pgRoot+"data.csv", []byte(report.String()), 0644))
	mustWiki(os.WriteFile(pgRoot+"data.sha256", []byte(sums.String()), 0644))
}
