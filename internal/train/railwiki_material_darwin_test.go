//go:build darwin && cgo && metal

package train

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode"
)

type namesExcerpt struct {
	Source string
	Offset int
	Text   string
}

func namesProse(c pixelCodec, v []rune) bool {
	if len(v) != wikiWindowRunes {
		return false
	}
	hira, kanji, punct := 0, 0, 0
	distinct := map[rune]bool{}
	for j, r := range v {
		if _, ok := c.ids[r]; !ok {
			return false
		}
		if j > 1 && r == v[j-1] && r == v[j-2] {
			return false
		}
		if j > 0 && strings.ContainsRune(namesFirst, v[j-1]) && strings.ContainsRune(namesLast, r) {
			return false
		}
		switch {
		case unicode.Is(unicode.Hiragana, r):
			hira++
		case unicode.Is(unicode.Han, r):
			kanji++
		case unicode.Is(unicode.Katakana, r) || r == 'ー' || r == '々':
		case r == '。' || r == '、' || r == '・':
			if j == 0 || strings.ContainsRune("。、・", v[j-1]) {
				return false
			}
			punct++
		default:
			return false
		}
		distinct[r] = true
	}
	if hira < 3 || kanji < 1 || punct > 3 || len(distinct) < 8 {
		return false
	}
	s := string(v)
	return !strings.Contains(s, "渡した") && !strings.Contains(s, "受け取った")
}

func namesWikiPool(t *testing.T, c pixelCodec, pool map[string][]namesExcerpt) {
	f, e := os.Open(namesTextRoot + "articles.jsonl")
	mustWiki(e)
	defer f.Close()
	seen := map[string]bool{}
	scanner := bufio.NewScanner(f)
	rng := rand.New(rand.NewPCG(20261221, 34725))
	for scanner.Scan() {
		var row [2]string
		mustWiki(json.Unmarshal(scanner.Bytes(), &row))
		id := row[0]
		if seen[id] || qInt(id) <= 0 {
			t.Fatal("repeated page ID", id)
		}
		seen[id] = true
		text := []rune(row[1])
		n := len(text) - wikiWindowRunes + 1
		if n <= 0 {
			continue
		}
		split := "Wiki-train"
		if qInt(id)%20 == 0 {
			split = "Wiki-test"
		}
		// Random offset then wrap within this article, without concatenating
		// its beginning and end. Take at most one excerpt per page.
		start := rng.IntN(n)
		for j := range n {
			pos := (start + j) % n
			v := text[pos : pos+wikiWindowRunes]
			if namesProse(c, v) {
				pool[split] = append(pool[split], namesExcerpt{id, pos, string(v)})
				break
			}
		}
	}
	mustWiki(scanner.Err())
	if len(seen) != 72632 {
		t.Fatal("incorrect shard or skip", len(seen))
	}
}

func namesBookPool(t *testing.T, c pixelCodec, pool map[string][]namesExcerpt) [][]rune {
	var base [][]rune
	held, trained := map[string]bool{}, map[string]bool{}
	rng := rand.New(rand.NewPCG(20261221, 457))
	n := 0
	for _, paths := range [][2]string{{originalRoot + "manifest.json", originalRoot + "books/"}, {moreRoot + "catalog.json", moreRoot}} {
		for _, b := range readLongManifest(paths[0]) {
			split := "Book-train"
			start := 0
			text := readLongText(paths[1], b.ID)
			switch b.Split {
			case "train":
				trained[b.Author] = true
				if paths[1] != moreRoot {
					start = b.Start
					text = text[start : start+b.Used]
				}
				base = append(base, text)
				n += len(text)
			case "holdout":
				split = "Book-test"
				held[b.Author] = true
			default:
				continue
			}
			// Sample disjoint blocks rather than many overlapping neighbours.
			order := rng.Perm(len(text) / wikiWindowRunes)
			kept := 0
			for _, index := range order {
				pos := index * wikiWindowRunes
				v := text[pos : pos+wikiWindowRunes]
				if !namesProse(c, v) {
					continue
				}
				pool[split] = append(pool[split], namesExcerpt{b.ID, start + pos, string(v)})
				kept++
				if kept == 80 {
					break
				}
			}
		}
	}
	for a := range held {
		if trained[a] {
			t.Fatal("shared author", a)
		}
	}
	if len(base) != 457 || n != 12578913 || len(held) < 6 {
		t.Fatal("unexpected books", len(base), n, len(held))
	}
	return base
}

type namesSpan [wikiTargetRunes]rune

func namesSpans(x string) []namesSpan {
	v := []rune(x)
	if len(v) != wikiWindowRunes {
		panic("wrong excerpt length")
	}
	keys := make([]namesSpan, wikiPromptRunes+1)
	for i := range keys {
		keys[i] = namesSpan(v[i : i+wikiTargetRunes])
	}
	return keys
}

// Reject any evaluation candidate sharing 11 consecutive characters with
// the old training corpus. Index only the much smaller held-out side.
func namesContaminated(base [][]rune, pool map[string][]namesExcerpt) map[string]bool {
	seek := map[namesSpan][]string{}
	for _, k := range []string{"Wiki-test", "Book-test"} {
		for _, p := range pool[k] {
			for _, span := range namesSpans(p.Text) {
				seek[span] = append(seek[span], p.Text)
			}
		}
	}
	bad := map[string]bool{}
	scan := func(s []rune) {
		for i := 0; i+wikiTargetRunes <= len(s); i++ {
			for _, v := range seek[namesSpan(s[i:i+wikiTargetRunes])] {
				bad[v] = true
			}
		}
	}
	for _, txt := range base {
		scan(txt)
	}
	for _, r := range fitExamples() {
		for i, p := range r.Prompt {
			scan([]rune(p + r.End[i]))
		}
	}
	data := namesPairs()
	for _, k := range namesKinds[:4] {
		for _, g := range data.groups("train", k) {
			for j := range 4 {
				scan([]rune(g.prompt(j) + g.answer(j) + namesStop))
			}
		}
	}
	return bad
}

func namesTextOrder(seed int) []int {
	return rand.New(rand.NewPCG(uint64(seed), 20261221)).Perm(namesSteps)
}

func namesFileHash(path string) string {
	f, e := os.Open(path)
	mustWiki(e)
	defer f.Close()
	h := sha256.New()
	_, e = io.Copy(h, f)
	mustWiki(e)
	return fmt.Sprintf("%x  %s\n", h.Sum(nil), path)
}

func TestRailWikiPrepare(t *testing.T) {
	if os.Getenv("RN_MATERIAL") != "wiki" {
		t.Skip("RN_MATERIAL=wiki")
	}
	t.Chdir("../..")
	_, c := namesLoad(t, "Base")
	pool := map[string][]namesExcerpt{}
	namesWikiPool(t, c, pool)
	base := namesBookPool(t, c, pool)
	bad := namesContaminated(base, pool)
	t.Log("rejected overlapping held-out strings", len(bad))
	seen := map[namesSpan]bool{}
	var hashes, report strings.Builder
	for _, file := range []string{"build/wiki/ja.parquet", namesTextRoot + "articles.jsonl", originalRoot + "manifest.json", moreRoot + "catalog.json"} {
		hashes.WriteString(namesFileHash(file))
	}
	fmt.Fprintln(&report, "part,candidates,selected,sources,unique_chars,context_chars,target_chars,first_grid_targets,last_grid_targets")
	for j, part := range []string{"Wiki-test", "Book-test", "Wiki-train", "Book-train"} {
		src := pool[part]
		rng := rand.New(rand.NewPCG(20261221, uint64(j+1)))
		rng.Shuffle(len(src), func(a, b int) { src[a], src[b] = src[b], src[a] })
		want := namesSteps
		test := strings.HasSuffix(part, "-test")
		if test {
			want = wikiTestSamples
		}
		var buf strings.Builder
		enc := json.NewEncoder(&buf)
		people := map[string]bool{}
		letters := map[rune]int{}
		first, last, n := 0, 0, 0
	outer:
		for _, p := range src {
			if test && bad[p.Text] {
				continue
			}
			spans := namesSpans(p.Text)
			for _, span := range spans {
				if seen[span] {
					continue outer
				}
			}
			for _, span := range spans {
				seen[span] = true
			}
			for i, ch := range []rune(p.Text) {
				letters[ch]++
				if i >= wikiPromptRunes {
					first += qBool(strings.ContainsRune(namesFirst, ch))
					last += qBool(strings.ContainsRune(namesLast, ch))
				}
			}
			people[p.Source] = true
			mustWiki(enc.Encode(p))
			n++
			if n == want {
				break
			}
		}
		if n != want {
			t.Fatal(part, len(src), n, "need", want)
		}
		path := namesTextRoot + part + ".jsonl"
		mustWiki(os.WriteFile(path, []byte(buf.String()), 0644))
		hashes.WriteString(namesFileHash(path))
		fmt.Fprintf(&report, "%s,%d,%d,%d,%d,%d,%d,%d,%d\n", part, len(src), n, len(people), len(letters), n*wikiPromptRunes, n*wikiTargetRunes, first, last)
	}
	for _, seed := range qSeeds {
		var buf strings.Builder
		for _, v := range namesTextOrder(seed) {
			fmt.Fprintln(&buf, v)
		}
		path := fmt.Sprintf("%sorder-%d.txt", namesTextRoot, seed)
		mustWiki(os.WriteFile(path, []byte(buf.String()), 0644))
		hashes.WriteString(namesFileHash(path))
	}
	fmt.Print(report.String())
	for name, data := range map[string]string{"materials.sha256": hashes.String(), "sources.csv": report.String()} {
		mustWiki(os.WriteFile(namesTextRoot+name, []byte(data), 0644))
		saved, e := os.ReadFile(namesTextArchive + name)
		if !os.IsNotExist(e) && (e != nil || !slices.Equal(saved, []byte(data))) {
			t.Fatal("text corpus changed", name, e)
		}
	}
}
