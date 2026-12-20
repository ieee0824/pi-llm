//go:build darwin && cgo && metal

package train

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func TestWikiCoverage(t *testing.T) {
	codes, _, test := wikiSetup(t)
	for _, mode := range []string{"E", "F", "G", "e", "f", "g"} {
		c := codes[mode]
		hist := map[int]int{}
		for w, s := range c.enc {
			if w != "" {
				hist[len(s)]++
			}
		}
		fmt.Println(mode, "entries by length", hist, "escape", len(c.enc[""]), "dict bytes", len(c.table))
	}
	for i, s := range test {
		test[i] = s[3:]
	}
	wikiCoverage("windows", codes, test)
	const root = "build/prepare/hundred/"
	b, e := os.ReadFile(root + "manifest.json")
	mustWiki(e)
	var manifest []struct{ ID, Split string }
	mustWiki(json.Unmarshal(b, &manifest))
	var full []string
	for _, book := range manifest {
		if book.Split == "test" && validBookID(book.ID) {
			b, e := os.ReadFile(root + "books/" + book.ID + ".txt")
			mustWiki(e)
			full = append(full, strings.ReplaceAll(string(b), "\n", ""))
		}
	}
	wikiCoverage("books", codes, full)
}

func wikiCoverage(scope string, codes map[string]wikiCode, test []string) {
	for _, mode := range []string{"e", "f", "g"} {
		c := codes[mode]
		for _, group := range []string{"hiragana", "katakana", "kanji", "other", "all"} {
			n, one, total, raw, esc := 0, 0, 0, 0, 0
			for _, s := range test {
				for _, r := range s {
					name := "other"
					switch {
					case unicode.Is(unicode.Hiragana, r):
						name = "hiragana"
					case unicode.Is(unicode.Katakana, r):
						name = "katakana"
					case unicode.Is(unicode.Han, r):
						name = "kanji"
					}
					if group != name && group != "all" {
						continue
					}
					n++
					l := len(c.pack(string(r)))
					total += l
					raw += utf8.RuneLen(r)
					if l == 1 {
						one++
					}
					if c.enc[string(r)] == "" {
						esc++
					}
				}
			}
			fmt.Printf("%s,%s,%s,%d,%d,%d,%d,%d\n", scope, mode, group, n, one, esc, total, raw)
		}
	}
}
func (c wikiCode) continuation(m *model, prompt string, limit int) ([]rune, bool) {
	d := decoder(m, c.pixelCodec)
	var h vec
	_, k := utf8.DecodeRuneInString(prompt)
	for _, z := range append(c.pack(prompt[:k]), c.pack(prompt[k:])...) {
		h = d.push(z)
	}
	var result []rune
	var ids []int
	for len(result) < limit {
		scores := c.logits(m, &tape{eval: true}, h, absent, 0).x
		id := slices.Index(scores, slices.Max(scores))
		ids = append(ids, id)
		s, ok := c.unit(ids)
		if !ok {
			return result, false
		}
		if s != "" {
			result = append(result, []rune(s)...)
			ids = nil
		}
		if len(result) < limit {
			h = d.push(wikiSymbol(id))
		}
	}
	return result[:limit], true
}
func TestWikiGenerate(t *testing.T) {
	codes, _, test := wikiSetup(t)
	for seed := 42; seed <= 44; seed++ {
		for _, ch := range "ABEFGefg" {
			mode := string(ch)
			key := wikiKey(mode, seed)
			if _, e := os.Stat(key + ".csv"); e != nil {
				continue
			}
			if _, e := os.Stat(key + ".eval"); e == nil {
				continue
			}
			c := codes[mode]
			dict, e := os.ReadFile(key + ".dict")
			mustWiki(e)
			if !slices.Equal(dict, c.table) {
				t.Fatal(key)
			}
			m := c.model(seed, 96, 320)
			mustWiki(m.load(key + ".safetensors"))
			n1, n12, rep, tri, invalid, bad1 := 0, 0, 0, 0, 0, 0
			var samples strings.Builder
			for i, s := range test {
				r := []rune(s)
				limit := 1
				if i < 32 {
					limit = 12
				}
				prompt := string(r[:4])
				out, ok := c.continuation(m, prompt, limit)
				if len(out) == 0 {
					bad1++
				} else if out[0] == r[4] {
					n1++
				}
				if i >= 32 {
					continue
				}
				if !ok {
					invalid++
				}
				seen := map[string]bool{}
				for j, x := range out {
					if x == r[4+j] {
						n12++
					}
					if j >= 2 {
						w := string(out[j-2 : j+1])
						if seen[w] {
							rep++
						}
						seen[w] = true
						tri++
					}
				}
				fmt.Fprintf(&samples, "%q\t%q\t%t\n", prompt, string(out), ok)
			}
			for _, s := range []string{"吾輩は猫である。", "雨の降る夜", "彼女は静かに"} {
				out, ok := c.continuation(m, s, 12)
				fmt.Fprintf(&samples, "%q\t%q\t%t\n", s, string(out), ok)
			}
			mustWiki(os.WriteFile(key+".samples", []byte(samples.String()), 0644))
			row := fmt.Sprintf("%d,%d,%d,%d,%d,%d", n1, bad1, n12, invalid, rep, tri)
			fmt.Println(key, row)
			mustWiki(os.WriteFile(key+".eval", []byte(row), 0644))
		}
	}
}

// Exploratory: trace which dictionary entries actually occur in the same
// 2,048 draws used for each fit. Contexts and target runs are split as in training.
func TestWikiUsage(t *testing.T) {
	codes, train, test := wikiSetup(t)
	for seed := 42; seed <= 44; seed++ {
		rng := rand.New(rand.NewPCG(uint64(seed), 15))
		drawn := make([]string, 2048)
		for j := range drawn {
			drawn[j] = train[rng.IntN(len(train))]
		}
		for _, ch := range "EFGefg" {
			c := codes[string(ch)]
			seen := map[string]bool{}
			var units, multi, escapes, unseen int
			read := func(s string, learning bool) {
				var ids []int
				for _, z := range c.pack(s) {
					ids = append(ids, z[0])
					w, ok := c.unit(ids)
					if !ok {
						t.Fatal(ch, s)
					}
					if w == "" {
						continue
					}
					ids = nil
					if c.enc[w] == "" {
						if !learning {
							escapes++
						}
						continue
					}
					if learning {
						seen[w] = true
						continue
					}
					units++
					if !seen[w] {
						unseen++
					}
					if utf8.RuneCountInString(w) > 1 {
						multi++
					}
				}
			}
			for _, s := range drawn {
				read(s[:3], true)
				read(s[3:], true)
			}
			for _, s := range test {
				read(s[3:], false)
			}
			fmt.Printf("usage,%c,%d,%d,%d,%d,%d,%d\n", ch, seed, len(seen), units, multi, escapes, unseen)
		}
	}
}
