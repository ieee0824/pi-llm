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
	"unicode/utf8"
)

const (
	mpRoot    = "build/more-prose/"
	mpArchive = "experiments/2026-12-22-more-prose/"
	mpN       = pgSteps * pgHalf
)

// Slice at UTF-8 boundaries, keeping exact 16-character strings as keys.
// No probabilistic membership test is needed.
type mpIndex map[string]struct{}

func (seen mpIndex) add(text string, record bool) bool {
	var starts [16]int
	overlap, n := false, 0
	if !utf8.ValidString(text) {
		panic("invalid text")
	}
	take := func(end int) {
		if n >= 16 {
			k := text[starts[n%16]:end]
			if _, ok := seen[k]; ok {
				overlap = true
			}
			if record {
				seen[k] = struct{}{}
			}
		}
		starts[n%16] = end
		n++
	}
	for i := range text {
		take(i)
	}
	take(len(text))
	return overlap
}

func TestMoreProseIndex(t *testing.T) {
	const letters = "一二三四五六七八九十１２３４AB"
	m := mpIndex{}
	if m.add("あ"+letters+"え", true) || len(m) != 3 || !m.add(letters, false) || m.add("二三四五六七八九十１２３４AB", false) || m.add("二三四五六七八九十１２３４AB界", false) || len(m) != 3 {
		t.Fatal("UTF-8 overlap")
	}
}

type mpBank struct {
	seen                           mpIndex
	authors, oldWiki, previousBook map[string]bool
	byID                           map[string]string
	offsets                        [2]map[string][]int
	previous                       [2][]namesExcerpt
	repeats                        [2]int
}

func mpPrior(t *testing.T) *mpBank {
	b := &mpBank{seen: make(mpIndex, 11_000_000), authors: map[string]bool{}, oldWiki: map[string]bool{}, previousBook: map[string]bool{}, byID: map[string]string{}}
	for _, path := range []string{originalRoot + "manifest.json", moreRoot + "catalog.json"} {
		for _, v := range readLongManifest(path) {
			if old := b.byID[v.ID]; old != "" && old != v.Author {
				t.Fatal("two authors", v.ID)
			}
			b.byID[v.ID] = v.Author
		}
	}
	note := func(doc int, v namesExcerpt) {
		if doc == 0 {
			b.oldWiki[v.Source] = true
		} else if b.byID[v.Source] == "" {
			t.Fatal("author", v.Source)
		}
	}
	for doc, source := range pgDocs {
		b.offsets[doc] = map[string][]int{}
		rnRead(pgPath(source, "train"), func(v namesExcerpt) {
			note(doc, v)
			b.previous[doc] = append(b.previous[doc], v)
			b.offsets[doc][v.Source] = append(b.offsets[doc][v.Source], v.Offset)
			if doc == 1 {
				b.authors[b.byID[v.Source]] = true
			}
		})
		for _, v := range b.offsets[doc] {
			slices.Sort(v)
		}
		if len(b.previous[doc]) != mpN {
			t.Fatal("prior training count")
		}
	}
	for _, doc := range []int{0, 1} {
		for _, v := range b.previous[doc] {
			if b.seen.add(v.Text, false) {
				b.repeats[doc]++
			}
			b.seen.add(v.Text, true)
		}
	}
	for doc, source := range pgDocs {
		for _, part := range pgSubsets {
			if part == "train" {
				continue
			}
			rnRead(pgPath(source, part), func(v namesExcerpt) {
				note(doc, v)
				b.seen.add(v.Text, true)
				if doc == 1 {
					b.authors[b.byID[v.Source]] = true
				}
			})
		}
		for _, part := range []string{"train", "test"} {
			rnRead(namesTextRoot+source+"-"+part+".jsonl", func(v namesExcerpt) {
				note(doc, v)
				b.seen.add(v.Text, true)
			})
		}
	}
	for _, p := range []string{rnRoot + "find.jsonl", rnRoot + "confirm.jsonl", rnRoot + "patch.jsonl", ulRoot + "test.jsonl", ulRoot + "reserve.jsonl", rsRoot + "fresh.jsonl"} {
		i := 0
		rnRead(p, func(v namesExcerpt) {
			note(i/128, v)
			b.seen.add(v.Text, true)
			if i >= 128 {
				b.previousBook[b.byID[v.Source]] = true
			}
			i++
		})
		if i != 256 {
			t.Fatal("earlier probe", p, i)
		}
	}
	return b
}

func mpRanges(v namesExcerpt, offsets map[string][]int) bool {
	old := offsets[v.Source]
	j, _ := slices.BinarySearch(old, v.Offset-64)
	return j < len(old) && old[j] < v.Offset+65
}

func mpEligible(t *testing.T, b *mpBank, c pixelCodec) ([]namesExcerpt, map[string][]namesExcerpt, []string) {
	// Use the held-out ID rule and the same text filters, with a
	// fresh tiling. No already-tested articles or training authors.
	rng := rand.New(rand.NewPCG(20261222, 37623))
	f, e := os.Open(namesTextRoot + "articles.jsonl")
	mustWiki(e)
	r := bufio.NewScanner(f)
	var wiki []namesExcerpt
	for r.Scan() {
		var row [2]string
		mustWiki(json.Unmarshal(r.Bytes(), &row))
		if !b.oldWiki[row[0]] && qInt(row[0])%20 == 0 {
			wiki = append(wiki, pgWindows(c, rng, []rune(row[1]), row[0], 0, 1)...)
		}
	}
	mustWiki(r.Err())
	mustWiki(f.Close())
	books := map[string][]namesExcerpt{}
	for _, v := range readLongManifest(moreRoot + "catalog.json") {
		if v.Split != "holdout" || b.authors[v.Author] {
			continue
		}
		books[v.Author] = append(books[v.Author], pgWindows(c, rng, readLongText(moreRoot, v.ID), v.ID, 0, 0)...)
	}
	var eligible []string
	rng.Shuffle(len(wiki), func(i, j int) { wiki[i], wiki[j] = wiki[j], wiki[i] })
	for _, author := range slices.Sorted(maps.Keys(books)) {
		rows := slices.DeleteFunc(books[author], func(v namesExcerpt) bool { return b.seen.add(v.Text, false) })
		rng.Shuffle(len(rows), func(i, j int) { rows[i], rows[j] = rows[j], rows[i] })
		books[author] = rows
		if len(rows) >= 40 {
			eligible = append(eligible, author)
		}
	}
	slices.SortStableFunc(eligible, func(a, d string) int {
		if b.previousBook[a] != b.previousBook[d] {
			return qBool(b.previousBook[a]) - qBool(b.previousBook[d])
		}
		return len(books[d]) - len(books[a])
	})
	fmt.Println("eligible heldout", len(wiki), len(eligible))
	if len(wiki) < 256 || len(eligible) < 4 {
		t.Fatal("heldout pool")
	}
	return wiki, books, eligible
}
func mpData(t *testing.T, c pixelCodec) map[string][]byte {
	b := mpPrior(t)
	wiki, books, writers := mpEligible(t, b, c)
	pool, _, _ := pgPool(t, c)
	files := map[string][]byte{}
	var sums, report strings.Builder
	freeze := func(name string, data []byte) {
		files[name] = data
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(data), mpRoot+name)
	}
	fmt.Fprintln(&report, "split,source,windows,labels,documents,authors,same_documents_as_base_train,same_authors_as_base_train,writers_in_previous_probes,windows_sharing_16_chars_with_earlier_train_window")
	trainAuthors := map[string]bool{}
	for _, v := range b.previous[1] {
		trainAuthors[b.byID[v.Source]] = true
	}
	stats := func(part string, doc int, rows []namesExcerpt) {
		ids, authors := map[string]bool{}, map[string]bool{}
		same, wrote, shared, repeated := 0, 0, 0, 0
		if part == "Again" {
			repeated = b.repeats[doc]
		}
		for _, v := range rows {
			ids[v.Source] = true
			if doc == 1 {
				authors[b.byID[v.Source]] = true
			}
		}
		for k := range ids {
			same += qBool(len(b.offsets[doc][k]) > 0)
		}
		for k := range authors {
			wrote += qBool(trainAuthors[k])
			shared += qBool(b.previousBook[k])
		}
		fmt.Fprintf(&report, "%s,%s,%d,%d,%d,%d,%d,%d,%d,%d\n", part, pgDocs[doc], len(rows), 64*len(rows), len(ids), len(authors), same, wrote, shared, repeated)
	}
	for doc := range 2 {
		stats("Again", doc, b.previous[doc])
	}
	write := func(part string, doc int, rows []namesExcerpt) {
		stats(part, doc, rows)
		var txt bytes.Buffer
		out := json.NewEncoder(&txt)
		for _, v := range rows {
			mustWiki(out.Encode(v))
		}
		freeze(pgDocs[doc]+"-"+part+".jsonl", txt.Bytes())
	}
	take := func(list *[]namesExcerpt) namesExcerpt {
		for len(*list) > 0 {
			v := (*list)[0]
			*list = (*list)[1:]
			if b.seen.add(v.Text, false) {
				continue
			}
			b.seen.add(v.Text, true)
			return v
		}
		t.Fatal("short source")
		return namesExcerpt{}
	}
	authors := writers[:4]
	for j, part := range []string{"test", "reserve"} {
		if j == 1 && len(writers) >= 8 {
			authors = writers[4:8]
		}
		var a, d []namesExcerpt
		for i := range 128 {
			w := take(&wiki)
			if b.oldWiki[w.Source] {
				t.Fatal("article reused", part)
			}
			b.oldWiki[w.Source] = true
			a = append(a, w)
			name := authors[i%4]
			passages := books[name]
			b0 := take(&passages)
			if b.byID[b0.Source] != name || b.authors[name] {
				t.Fatal("wrong author", part)
			}
			books[name] = passages
			d = append(d, b0)
		}
		write(part, 0, a)
		write(part, 1, d)
	}
	for doc, source := range pgDocs {
		var samples []namesExcerpt
		for _, v := range pool[source+"-train"] {
			if mpRanges(v, b.offsets[doc]) || b.seen.add(v.Text, false) {
				continue
			}
			if doc == 0 && qInt(v.Source)%20 <= 1 {
				t.Fatal("article partition")
			}
			b.seen.add(v.Text, true)
			samples = append(samples, v)
			if len(samples) == mpN {
				break
			}
		}
		if len(samples) != mpN {
			t.Fatalf("short train %s %d", source, len(samples))
		}
		write("New", doc, samples)
	}
	freeze("sources.csv", []byte(report.String()))
	files["data.sha256"] = []byte(sums.String())
	return files
}

func TestMoreProseData(t *testing.T) {
	if os.Getenv("PROSE_DATA") != "1" {
		t.Skip("PROSE_DATA=1")
	}
	t.Chdir("../..")
	mustWiki(os.MkdirAll(mpRoot, 0755))
	files := mpData(t, pgCodec(t))
	for _, name := range slices.Sorted(maps.Keys(files)) {
		path := mpRoot + name
		old, e := os.ReadFile(path)
		if e == nil && !bytes.Equal(old, files[name]) {
			t.Fatal("data changed", name)
		}
		if e != nil && !os.IsNotExist(e) {
			t.Fatal(e)
		}
		mustWiki(os.WriteFile(path, files[name], 0644))
	}
	fmt.Print(string(files["sources.csv"]), string(files["data.sha256"]))
}
