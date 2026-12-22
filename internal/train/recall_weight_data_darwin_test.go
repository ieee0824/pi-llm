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
	awRoot    = "build/recall-weight/"
	awArchive = "experiments/2026-12-22-recall-weight/"
	awInput   = "945304691bcc1da5c2652d15ec55a44357a0f5c7e82129e35c3384aac184e867"
	awTrainN  = 384
	awN       = 128
)

func awManifest(t *testing.T) string {
	var b bytes.Buffer
	for _, f := range []string{"train.jsonl", "test.jsonl", "sources.csv"} {
		path := awRoot + f
		fmt.Fprintf(&b, "%s  %s\n", pgHash(t, path), path)
	}
	return b.String()
}
func awLoad(t *testing.T, c pixelCodec, split string) [][]symbol {
	if ulDigest(awManifest(t)) != awInput || pgHash(t, awRoot+"data.sha256") != awInput {
		t.Fatal("input manifest")
	}
	var rows [][]symbol
	rnRead(awRoot+split+".jsonl", func(x namesExcerpt) {
		v := c.encode(x.Text)
		if len(v) < ncPrefix+ncTail {
			t.Fatal("short input")
		}
		for _, z := range v {
			if z[0] < 256 {
				t.Fatal("byte input")
			}
		}
		rows = append(rows, v[:ncPrefix+ncTail:ncPrefix+ncTail])
	})
	if len(rows) != 2*map[string]int{"train": awTrainN, "test": awN}[split] {
		t.Fatal("count")
	}
	return rows
}
func TestRecallWeightData(t *testing.T) {
	if os.Getenv("AW_DATA") != "1" {
		t.Skip("AW_DATA=1")
	}
	t.Chdir("../..")
	c := pgCodec(t)
	b, _, _, _ := ncCandidates(t, c)
	ncRows(t, c, "test")
	frRows(t, c)
	rpRows(t, c)
	rdRows(t, c)
	avoid := map[string]bool{}
	for _, prior := range []struct {
		path string
		n    int
	}{{ncRoot, ncN}, {frRoot, frN}, {rpRoot, rpN}, {rdRoot, rdN}} {
		i := 0
		rnRead(prior.path+"test.jsonl", func(x namesExcerpt) {
			if b.seen.add(x.Text, false) {
				t.Fatal("prior overlap", prior.path, i)
			}
			b.seen.add(x.Text, true)
			if i < prior.n {
				if prior.path == rdRoot {
					avoid[x.Source] = true
				}
				b.oldWiki[x.Source] = true
			} else {
				b.previousBook[b.byID[x.Source]] = true
			}
			i++
		})
		if i != prior.n*2 {
			t.Fatal("prior count", prior.path)
		}
	}
	for _, path := range []string{pgPath("Wiki", "train"), mpRoot + "Wiki-New.jsonl", namesTextRoot + "Wiki-train.jsonl"} {
		rnRead(path, func(x namesExcerpt) { avoid[x.Source] = true })
	}
	var src, train, test bytes.Buffer
	fmt.Fprintln(&src, "split,source,index,id,offset,prior_eval,sha256")
	emit := func(x namesExcerpt, buf *bytes.Buffer, split, doc string, index int, prior bool) {
		mustWiki(json.NewEncoder(buf).Encode(x))
		fmt.Fprintf(&src, "%s,%s,%d,%s,%d,%t,%s\n", split, doc, index, x.Source, x.Offset, prior, ulDigest(x.Text))
	}
	rng := rand.New(rand.NewPCG(20261222, 1040))
	for _, doc := range pgDocs {
		var all []namesExcerpt
		rnRead(mpRoot+doc+"-New.jsonl", func(x namesExcerpt) { all = append(all, x) })
		if len(all) != 49152 {
			t.Fatal("training pool", doc, len(all))
		}
		for i, j := range rng.Perm(len(all))[:awTrainN] {
			x := all[j]
			if !b.seen.add(x.Text, false) {
				t.Fatal("missing training window", i)
			}
			emit(x, &train, "train", doc, i, false)
		}
	}
	rng = rand.New(rand.NewPCG(20261222, 1041))
	var wiki []namesExcerpt
	f, e := os.Open(namesTextRoot + "articles.jsonl")
	mustWiki(e)
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 8<<20)
	for sc.Scan() {
		var row [2]string
		mustWiki(json.Unmarshal(sc.Bytes(), &row))
		if qInt(row[0])%20 == 0 && !avoid[row[0]] {
			wiki = append(wiki, frWindows(c, rng, b.seen, row[0], []rune(row[1]), 1)...)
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
	writers = slices.DeleteFunc(writers, func(w string) bool { return len(books[w]) < awN/8 })
	slices.SortStableFunc(writers, func(a, b string) int { return len(books[b]) - len(books[a]) })
	fmt.Println("candidate articles, authors", len(wiki), len(writers))
	if len(writers) < 8 || len(wiki) < awN {
		t.Fatal("too few candidates")
	}
	pick := func(v []namesExcerpt, w string, off, limit int) {
		rng.Shuffle(len(v), func(i, j int) { v[i], v[j] = v[j], v[i] })
		distinct := map[string]bool{}
		n, old := 0, 0
		for _, x := range v {
			if b.seen.add(x.Text, false) {
				continue
			}
			b.seen.add(x.Text, true)
			doc, prior := "Wiki", b.oldWiki[x.Source]
			if w == "" {
				if avoid[x.Source] || distinct[x.Source] || qInt(x.Source)%20 != 0 {
					t.Fatal("article")
				}
			} else {
				if b.byID[x.Source] != w || b.authors[w] {
					t.Fatal("author")
				}
				doc, prior = "Book", b.previousBook[w]
			}
			distinct[x.Source] = true
			old += qBool(prior)
			frEncode(t, c, x.Text)
			emit(x, &test, "test", doc, off+n, prior)
			n++
			if n == limit {
				fmt.Println(doc, off, "ids", len(distinct), "previous", old)
				return
			}
		}
		t.Fatal("not enough distinct passages", off, n)
	}
	pick(wiki, "", 0, awN)
	for i, w := range writers[:8] {
		pick(books[w], w, i*awN/8, awN/8)
	}
	mustWiki(os.MkdirAll(awRoot, 0755))
	for name, raw := range map[string][]byte{"train.jsonl": train.Bytes(), "test.jsonl": test.Bytes(), "sources.csv": src.Bytes()} {
		path := awRoot + name
		if x, e := os.ReadFile(path); e == nil {
			if !bytes.Equal(x, raw) {
				t.Fatal("file changed", path)
			}
		} else if os.IsNotExist(e) {
			mustWiki(os.WriteFile(path, raw, 0600))
		} else {
			t.Fatal(e)
		}
	}
	man := awManifest(t)
	fmt.Print(man)
	fmt.Println("combined", ulDigest(man))
	if ulDigest(man) != awInput {
		t.Fatal("manifest mismatch")
	}
	mustWiki(os.WriteFile(awRoot+"data.sha256", []byte(man), 0600))
}
