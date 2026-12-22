//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"os"
	"slices"
	"testing"
)

func TestMoreProseRanges(t *testing.T) {
	rows := map[string][]int{"x": {0, 130}}
	for n, want := range map[int]bool{0: true, 1: true, 64: true, 65: false, 66: true, 129: true, 130: true, 194: true, 195: false} {
		if mpRanges(namesExcerpt{Source: "x", Offset: n}, rows) != want || mpRanges(namesExcerpt{Source: "y", Offset: n}, rows) {
			t.Fatal(n)
		}
	}
}

// Independent check after building the corpus: key by exactly 16
// encoded characters, and force every teacher window into one batch.
func TestMoreProseAudit(t *testing.T) {
	if os.Getenv("PROSE_AUDIT") != "1" {
		t.Skip("PROSE_AUDIT=1")
	}
	t.Chdir("../..")
	c := pgCodec(t)
	prior, novel := pgRead(t, c, "train"), mpRead(t, c, "New")
	seen := make(map[[16]uint16]uint8, 11_000_000)
	authors, ids := map[string]string{}, map[string]string{}
	for _, src := range []string{originalRoot + "manifest.json", moreRoot + "catalog.json"} {
		for _, v := range readLongManifest(src) {
			authors[v.ID] = v.Author
		}
	}
	for j, part := range []string{"Again", "New", "test", "reserve"} {
		for doc, d := range pgDocs {
			path := mpRoot + d + "-" + part + ".jsonl"
			if part == "Again" {
				path = pgPath(d, "train")
			}
			n := 0
			rnRead(path, func(v namesExcerpt) {
				id := v.Source
				if doc == 1 {
					id = authors[id]
					if id == "" {
						t.Fatal("author")
					}
				}
				unit := d + ":" + id
				split := part
				if j < 2 {
					split = "train"
				}
				if prev := ids[unit]; prev != "" && prev != split {
					t.Fatal("source crossed split", unit)
				}
				ids[unit] = split
				z := c.encode(v.Text)
				if len(z) != 65 {
					t.Fatal("size")
				}
				var encoded [65]uint16
				for k, u := range z {
					if u[0] < 256 || u[0] >= 4352 {
						t.Fatal("fallback byte")
					}
					encoded[k] = uint16(u[0])
				}
				for start := range 50 {
					key := [16]uint16(encoded[start : start+16])
					if x := seen[key]; x != 0 && part != "Again" {
						t.Fatal("shared text", part, d, n, x)
					}
				}
				for start := range 50 {
					seen[[16]uint16(encoded[start:start+16])] = uint8(j + 1)
				}
				n++
			})
			if j < 2 && n != mpN || j >= 2 && n != 128 {
				t.Fatal(part, n)
			}
			fmt.Println(part, d, n, len(seen))
		}
	}
	for _, seed := range pgSeeds {
		model, codec, start := pgChecked(t, pgName("Target", seed))
		s := pgStudy{c: codec, seed: seed, order: pgOrderHash(pgOrder(prior, seed))}
		opt, _ := s.restore(t, start.Name, pgSteps)
		for _, key := range model.names {
			if !slices.Equal(model.w[key].x, opt.m.w[key].x) {
				t.Fatal("restore", key)
			}
		}
		for j, corpus := range [][2][][]symbol{prior, novel} {
			order := pgOrder(corpus, seed+1000000)
			used := map[*symbol]bool{}
			if len(order) != pgSteps {
				t.Fatal("batches")
			}
			for _, batch := range order {
				if len(batch) != 8 {
					t.Fatal("batch rows")
				}
				for _, row := range batch {
					p := &row[0]
					if used[p] {
						t.Fatal("reused row")
					}
					used[p] = true
				}
			}
			if len(used) != mpN*2 {
				t.Fatal("coverage")
			}
			for _, doc := range corpus {
				for _, row := range doc {
					if !used[&row[0]] {
						t.Fatal("missing row")
					}
				}
			}
			fmt.Println(seed, mpArms[j+1], pgOrderHash(order), len(used)*64)
		}
	}
}
