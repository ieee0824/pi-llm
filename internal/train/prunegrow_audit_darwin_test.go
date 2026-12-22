//go:build darwin && cgo && metal

package train

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// Independently check the serialized data, including source positions and the
// train/test barrier. It does not load a model or make predictions.
func TestPruneGrowAudit(t *testing.T) {
	if os.Getenv("PG_AUDIT") != "1" {
		t.Skip("PG_AUDIT=1")
	}
	t.Chdir("../..")
	c := pgCodec(t)
	if pgHash(t, pgRoot+"data.sha256") != pgDigest {
		t.Fatal("manifest changed")
	}
	scan := func(path string, read func([]byte)) {
		f, e := os.Open(path)
		mustWiki(e)
		defer f.Close()
		a := bufio.NewScanner(f)
		for a.Scan() {
			read(a.Bytes())
		}
		mustWiki(a.Err())
	}
	old := map[string]bool{}
	scan(namesTextRoot+"Wiki-test.jsonl", func(b []byte) {
		var x namesExcerpt
		mustWiki(json.Unmarshal(b, &x))
		old[x.Source] = true
	})
	held := map[string]bool{}
	all := map[string]bool{}
	unit := map[string]string{}
	authors := map[string]string{}
	expected := map[string][]namesExcerpt{}
	files := map[string]map[rune]int{}
	stats := map[string]int{}
	for _, f := range []string{originalRoot + "manifest.json", moreRoot + "catalog.json"} {
		for _, r := range readLongManifest(f) {
			if r.Split == "train" {
				authors[r.ID] = r.Author
			}
		}
	}
	for _, p := range []string{"test", "reserve", "dev", "cal", "train"} {
		for _, d := range pgDocs {
			counts := map[rune]int{}
			label := d + "," + p
			files[label] = counts
			scan(pgPath(d, p), func(b []byte) {
				var x namesExcerpt
				mustWiki(json.Unmarshal(b, &x))
				chars := []rune(x.Text)
				if all[x.Text] || len(chars) != 65 || x.Offset < 0 {
					t.Fatal("repeated or malformed excerpt", label)
				}
				all[x.Text] = true
				src := d + "-" + x.Source
				u := src
				if d == "Book" {
					if authors[x.Source] == "" {
						t.Fatal("unknown author")
					}
					u = "Author-" + authors[x.Source]
				} else if old[x.Source] || (p == "cal" && qInt(x.Source)%20 != 1) || (p == "train" && qInt(x.Source)%20 < 2) || (p != "cal" && p != "train" && qInt(x.Source)%20 != 0) {
					t.Fatal("article leak")
				}
				if unit[u] != "" && unit[u] != p {
					t.Fatal("crossed split", u)
				}
				unit[u] = p
				for i := 0; i+17 <= len(chars); i++ {
					if held[string(chars[i:i+17])] {
						t.Fatal("17-gram crossed partitions", label)
					}
				}
				if p != "train" {
					for i := 0; i+17 <= len(chars); i++ {
						held[string(chars[i:i+17])] = true
					}
				}
				for i, r := range chars {
					if _, ok := c.ids[r]; !ok {
						t.Fatal("out of vocabulary")
					}
					if i > 0 {
						counts[r]++
					}
				}
				stats[label]++
				expected[src] = append(expected[src], x)
			})
			if stats[label] != pgQuantity(p) {
				t.Fatal("wrong count", label)
			}
		}
	}
	check := func(src string, v []rune) {
		a := expected[src]
		slices.SortFunc(a, func(x, y namesExcerpt) int { return x.Offset - y.Offset })
		end := 0
		for _, x := range a {
			if x.Offset < end || x.Offset+65 > len(v) || string(v[x.Offset:x.Offset+65]) != x.Text {
				t.Fatal("overlap or wrong offsets", src)
			}
			end = x.Offset + 65
		}
		delete(expected, src)
	}
	scan(namesTextRoot+"articles.jsonl", func(b []byte) {
		var x [2]string
		mustWiki(json.Unmarshal(b, &x))
		src := "Wiki-" + x[0]
		if len(expected[src]) > 0 {
			check(src, []rune(x[1]))
		}
	})
	for j, f := range []string{originalRoot + "manifest.json", moreRoot + "catalog.json"} {
		dir := moreRoot
		if j == 0 {
			dir = originalRoot + "books/"
		}
		for _, r := range readLongManifest(f) {
			if r.Split == "train" {
				check("Book-"+r.ID, readLongText(dir, r.ID))
			}
		}
	}
	if len(expected) != 0 {
		t.Fatal("missing sources", len(expected))
	}
	var out strings.Builder
	fmt.Fprintln(&out, "source,split,windows,targets,unique_target_characters,targets_absent_from_train,targets_with_under_ten_train_labels")
	for _, part := range pgSubsets {
		for _, doc := range pgDocs {
			key := doc + "," + part
			n, missing, rare := 0, 0, 0
			for ch, v := range files[key] {
				k := files["Book,train"][ch] + files["Wiki,train"][ch]
				if k == 0 {
					missing += v
				}
				if k < 10 {
					rare += v
				}
				n += v
			}
			fmt.Fprintf(&out, "%s,%d,%d,%d,%d,%d\n", key, stats[key], n, len(files[key]), missing, rare)
		}
	}
	fmt.Print(out.String())
	fmt.Printf("verified %d disjoint source spans, indexed %d protected 17-grams\n", len(all), len(held))
	mustWiki(os.WriteFile(pgRoot+"audit.csv", []byte(out.String()), 0644))
}
