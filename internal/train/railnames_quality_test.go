package train

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	namesTextRoot    = "build/yamanote-names-wiki/"
	namesTextArchive = "experiments/2026-12-21-yamanote-names-wiki/"
	wikiPromptRunes  = 8
	wikiTargetRunes  = 11
	wikiWindowRunes  = wikiPromptRunes + wikiTargetRunes
	wikiTestSamples  = 512
)

// Parse materialised text with a separate grammar. Do not use the
// generator's answer function or trust the row number for either role.
var namesStatement = regexp.MustCompile(`^([\p{Han}]{1,2})(が|に)([\p{Han}]{1,2})(が|に)([本鍵傘箱花鈴袋紙])を渡した。(渡した|受け取った)のは$`)

func TestRailNamesQuality(t *testing.T) {
	t.Chdir("../..")
	mustWiki(os.MkdirAll(namesRoot, 0755))
	namesMaterial(t, namesPairs(), pixelCodec{})
	mustWiki(os.MkdirAll(namesTextRoot, 0755))
	known := map[string]bool{}
	parts := map[string]string{}
	prompts := map[string]bool{}
	pairs := map[[2]string]string{}
	single, initial := map[rune]int{}, map[rune]int{}
	type stats struct {
		n, sender, first, normal int
		pair                     map[[2]string]bool
		names                    map[string]int
		letters                  [2]map[rune]int
		mixed                    [3]int
	}
	var report strings.Builder
	fmt.Fprintln(&report, "split,kind,n,pairs,names,min_per_name,max_per_name,initials,finals,sender,answer_earlier,normal_order,recombined_known_0,recombined_known_1,recombined_known_2")
	for _, split := range []string{"train", "dev", "test", "reserve"} {
		fs, err := os.Open(namesRoot + split + ".jsonl")
		mustWiki(err)
		scan := bufio.NewScanner(fs)
		totals := map[string]*stats{}
		groups := map[string]map[string]bool{}
		for scan.Scan() {
			var row [4]string
			mustWiki(json.Unmarshal(scan.Bytes(), &row))
			tag, _, ok := strings.Cut(row[0], "-")
			kind := strings.TrimPrefix(tag, split)
			if !ok || len(kind) != 1 || !strings.Contains("ABCDE", kind) || prompts[row[2]] {
				t.Fatal("malformed or duplicate", row)
			}
			prompts[row[2]] = true
			x := namesStatement.FindStringSubmatch(row[2])
			if x == nil || x[2] == x[4] || x[1] == x[3] {
				t.Fatal("ill-formed Japanese", row)
			}
			a, b := x[1], x[3]
			subject, recipient := a, b
			if x[2] == "に" {
				subject, recipient = b, a
			}
			answer := subject
			if x[6] == "受け取った" {
				answer = recipient
			}
			if row[3] != answer+"。" {
				t.Fatal("role error", row, answer)
			}
			if groups[row[0]] == nil {
				groups[row[0]] = map[string]bool{}
			}
			groups[row[0]][subject+"/"+answer] = true
			key := [2]string{min(a, b), max(a, b)}
			if prev := pairs[key]; prev != "" && prev != tag {
				t.Fatal("pair overlap", prev, row)
			}
			pairs[key] = tag
			s := totals[kind]
			if s == nil {
				s = &stats{pair: map[[2]string]bool{}, names: map[string]int{}, letters: [2]map[rune]int{{}, {}}}
				totals[kind] = s
			}
			s.pair[key] = true
			s.n++
			s.sender += qBool(answer == subject)
			s.first += qBool(answer == a)
			s.normal += qBool(subject == a)
			s.names[answer]++
			first, other := []rune(answer), []rune(recipient)
			if answer == recipient {
				other = []rune(subject)
			}
			if len(first) != len(other) || (len(first) == 1) != (kind == "A") {
				t.Fatal("length", row)
			}
			for j, r := range first {
				s.letters[j][r]++
			}
			if split == "train" {
				known[answer] = true
				if kind == "A" {
					single[first[0]]++
				} else {
					initial[first[0]]++
				}
			}
			if kind == "E" {
				if known[answer] || (parts[answer] != "" && parts[answer] != split) {
					t.Fatal("unexpected E", row)
				}
				parts[answer] = split
			} else if !known[answer] {
				t.Fatal("untrained answer", row)
			}
			if kind != "A" && ((first[0] == other[0]) != (kind == "C") || (first[1] == other[1]) != (kind == "D")) {
				t.Fatal("wrong condition", row)
			}
		}
		mustWiki(scan.Err())
		mustWiki(fs.Close())
		for group, v := range groups {
			if len(v) != 4 {
				t.Fatal("missing reversal", group)
			}
		}
		for _, kind := range []string{"A", "B", "C", "D", "E"} {
			s := totals[kind]
			if s == nil {
				if kind != "E" || split != "train" {
					t.Fatal("missing", split, kind)
				}
				continue
			}
			if 2*s.sender != s.n || 2*s.first != s.n || 2*s.normal != s.n {
				t.Fatal("imbalance", split, kind)
			}
			low, high := s.n, 0
			for _, n := range s.names {
				low = min(low, n)
				high = max(high, n)
			}
			if low != high {
				t.Fatal("skewed names", split, kind)
			}
			if kind == "B" || kind == "E" {
				for p := range s.pair {
					a, b := []rune(p[0]), []rune(p[1])
					n := qBool(known[string([]rune{a[0], b[1]})]) + qBool(known[string([]rune{b[0], a[1]})])
					s.mixed[n]++
				}
			}
			fmt.Fprintf(&report, "%s,%s,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d\n", split, kind, s.n, len(s.pair), len(s.names), low, high, len(s.letters[0]), len(s.letters[1]), s.sender, s.first, s.normal, s.mixed[0], s.mixed[1], s.mixed[2])
		}
	}
	var shared []string
	for ch, v := range single {
		if n := initial[ch]; n > 0 {
			shared = append(shared, fmt.Sprintf("%c (%d/%d)", ch, v, n))
		}
	}
	slices.Sort(shared)
	t.Log("shared initial (single/two)", shared, "prompts", len(prompts), "names", len(known), "E", len(parts))
	if len(prompts) != 53920 || len(shared) != 6 || len(known) != 116 || len(parts) != 48 {
		t.Fatal("inventory")
	}
	data := []byte(report.String())
	if os.Getenv("RN_AUDIT") == "build" {
		mustWiki(os.WriteFile(namesTextRoot+"quality.csv", data, 0644))
	} else if saved, err := os.ReadFile(namesTextArchive + "quality.csv"); err != nil || !slices.Equal(saved, data) {
		t.Fatal("audit mismatch", err)
	}
}

// Post-hoc diagnostic: was the initial also used to begin longer names?
// For B/E, how many crossed names were present during training?
func namesBreakdown(out *strings.Builder, key, part, kind string, groups []qGroup, pred [][4]namesRow) {
	known := namesKnown()
	var classes [3][7]int
	for i, g := range groups {
		for j, z := range pred[i] {
			gold, alt := g.answer(j), g.answer(j^1)
			label := qBool(strings.Contains(namesFirst, gold))
			hybrid := false
			if kind != "A" {
				a, b := []rune(gold), []rune(alt)
				x, y := string([]rune{a[0], b[1]}), string([]rune{b[0], a[1]})
				label = qBool(known[x]) + qBool(known[y])
				hybrid = z.out == x+namesStop || z.out == y+namesStop
			}
			r := &classes[label]
			r[0]++
			r[1] += qBool(strings.HasPrefix(z.out, string([]rune(gold)[0])))
			r[2] += qBool(strings.HasPrefix(z.out, gold))
			r[3] += qBool(z.out == gold+namesStop)
			r[4] += qBool(z.margin() > 0)
			r[5] += qBool(strings.HasSuffix(z.out, namesStop) && known[strings.TrimSuffix(z.out, namesStop)])
			r[6] += qBool(hybrid)
		}
	}
	for i, r := range classes {
		if r[0] == 0 {
			continue
		}
		label := fmt.Sprintf("crossed_known_%d", i)
		if kind == "A" {
			label = []string{"one_only", "shared_initial"}[i]
		}
		fmt.Fprintf(out, "%s,%s,%s,%s,%d,%d,%d,%d,%d,%d,%d\n", key, part, kind, label, r[0], r[1], r[2], r[3], r[4], r[5], r[6])
	}
}

// Count strings, not identified people. This audit runs after selection and
// cannot feed the sampling algorithm. It also distinguishes the three
// informal names outside the grid from the actual held-out combinations.
func TestRailWikiSurfaceForms(t *testing.T) {
	if os.Getenv("RN_SURFACE") != "wiki" {
		t.Skip("RN_SURFACE=wiki")
	}
	t.Chdir("../..")
	names := map[string]string{"太郎": "probe", "太一": "probe", "次郎": "probe"}
	for i := range 12 {
		for j := range 12 {
			names[namesGrid(i, j)] = []string{"known", "known", "known", "known", "known", "known", "known", "known", "devE", "testE", "testE", "reserveE"}[j]
		}
	}
	counts := map[string][3]int{}
	// Every two-character grid position has equal weight in the question
	// stream. Natural prose may concentrate the same letters in a few words.
	var context, target [2]map[rune]int
	for j, path := range []string{"articles", "Wiki-train", "Book-train"} {
		if j > 0 {
			context[j-1], target[j-1] = map[rune]int{}, map[rune]int{}
		}
		f, err := os.Open(namesTextRoot + path + ".jsonl")
		mustWiki(err)
		scan := bufio.NewScanner(f)
		for scan.Scan() {
			var raw string
			if j == 0 {
				var article [2]string
				mustWiki(json.Unmarshal(scan.Bytes(), &article))
				raw = article[1]
			} else {
				var excerpt struct{ Text string }
				mustWiki(json.Unmarshal(scan.Bytes(), &excerpt))
				raw = excerpt.Text
				window := []rune(raw)
				if len(window) != wikiWindowRunes {
					t.Fatal("window length", path)
				}
				for i, r := range window {
					if i < wikiPromptRunes {
						context[j-1][r]++
					} else {
						target[j-1][r]++
					}
				}
			}
			prev := rune(0)
			for _, r := range raw {
				if strings.ContainsRune(namesFirst, prev) || prev == '太' || prev == '次' {
					key := string([]rune{prev, r})
					if _, ok := names[key]; ok {
						c := counts[key]
						c[j]++
						counts[key] = c
					}
				}
				prev = r
			}
		}
		mustWiki(scan.Err())
		mustWiki(f.Close())
	}
	var buf strings.Builder
	fmt.Fprintln(&buf, "group,text,raw_article_prefixes,wiki_windows,book_windows")
	var rows []string
	for k, group := range names {
		v := counts[k]
		if group != "probe" && v[1]+v[2] != 0 {
			t.Fatal("grid name leak", k)
		}
		rows = append(rows, fmt.Sprintf("%s,%s,%d,%d,%d", group, k, v[0], v[1], v[2]))
	}
	slices.Sort(rows)
	for _, r := range rows {
		fmt.Fprintln(&buf, r)
	}
	namesSaveTable(t, namesTextRoot, "surface-forms", buf.String())
	buf.Reset()
	fmt.Fprintln(&buf, "position,character,wiki_context,wiki_target,book_context,book_target")
	for pos, alphabet := range []string{namesFirst, namesLast} {
		for _, r := range alphabet {
			fmt.Fprintf(&buf, "%d,%c,%d,%d,%d,%d\n", pos+1, r, context[0][r], target[0][r], context[1][r], target[1][r])
		}
	}
	namesSaveTable(t, namesTextRoot, "letters", buf.String())
	for i, row := range fitCSV(t, namesTextArchive+"sources.csv") {
		if i < 2 {
			continue // Held-out excerpts.
		}
		for pos, alphabet := range []string{namesFirst, namesLast} {
			total := 0
			for _, r := range alphabet {
				total += target[i-2][r]
			}
			if total != qInt(row[7+pos]) {
				t.Fatal("letter count", row[0], pos, total)
			}
		}
	}
}
