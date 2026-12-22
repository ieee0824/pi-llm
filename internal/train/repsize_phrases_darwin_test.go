//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

var phraseList = []string{"その時、", "その後、", "1990年代には、", "そのまま、", "・フランス", "お前さん、", "「そうです。」", "お前の", "大阪市の", "、大正"}

type phraseCount struct{ N, Seen, Slots, Hits, Pairs, Triples, HasNext, Restart int }

func (v *phraseCount) add(a, w []rune) {
	v.N++
	n := len(w)
	v.Slots += max(0, len(a)-n+1)
	found := false
	for j := 0; j+n <= len(a); j++ {
		if a[j] != w[0] || !slices.Equal(a[j:j+n], w) {
			continue
		}
		found = true
		v.Hits++
		if j+n == len(a) {
			continue
		}
		v.HasNext++
		if a[j+n] != w[0] {
			continue
		}
		v.Restart++
		if j+2*n > len(a) || !slices.Equal(a[j+n:j+2*n], w) {
			continue
		}
		v.Pairs++
		if j+3*n <= len(a) && slices.Equal(a[j+2*n:j+3*n], w) {
			v.Triples++
		}
	}
	if found {
		v.Seen++
	}
}

func TestRepSizeCount(t *testing.T) {
	var c phraseCount
	for _, s := range []string{"その時、その時、その時、", "その時、そして", "そ", "の時、"} {
		c.add([]rune(s), []rune("その時、"))
	}
	if c.Hits != 4 || c.Seen != 2 || c.HasNext != 3 || c.Pairs != 2 || c.Triples != 1 || c.Restart != 3 {
		t.Fatal(c)
	}
}

func TestRepSizePhrases(t *testing.T) {
	key := os.Getenv("ONSET_PHRASES")
	if key == "" {
		t.Skip("ONSET_PHRASES=42 or all")
	}
	t.Chdir("../..")
	var results = pgTables{}
	results.line("phrases", "model,source,phrase,nchar,texts,possible_starts,containing,occurrences,twice,thrice,with_next,same_next,same_next_pct,per_million_starts")
	process := func(name string, rows [][]rune) {
		for _, group := range []int{0, 1, 2} {
			subset := rows
			if group != 2 {
				subset = rows[len(rows)/2*group : len(rows)/2*(group+1)]
			}
			for _, p := range phraseList {
				var c phraseCount
				w := []rune(p)
				for _, s := range subset {
					c.add(s, w)
				}
				results.line("phrases", "%s,%s,%s,%d,%d,%d,%d,%d,%d,%d,%d,%d,%s,%s", name, []string{"Wiki", "Book", "both"}[group], p, len(w), c.N, c.Slots, c.Seen, c.Hits, c.Pairs, c.Triples, c.HasNext, c.Restart, onAvg(100*c.Restart, c.HasNext), onAvg(1000000*c.Hits, c.Slots))
				if group == 2 && (name == "train" || name == "Target-42") {
					fmt.Println(name, p, c.Hits, c.Pairs, c.Triples, c.Restart, c.HasNext, c.Slots)
				}
			}
		}
	}
	var rows [][]rune
	c := pgCodec(t)
	for _, x := range pgRead(t, c, "train") {
		for _, s := range x {
			rows = append(rows, []rune(pgText(c, s)))
		}
	}
	process("train", rows)
	if key != "train" {
		for _, s := range pgSeeds {
			if key != "all" && key != fmt.Sprint(s) {
				continue
			}
			for _, arm := range onArms {
				name := pgName(arm, s)
				rows = nil
				for _, x := range pgCSV(t, pgRoot+name+"-local.csv", 6) {
					if x[2] == "greedy" {
						rows = append(rows, []rune(x[5])[:48])
					}
				}
				if len(rows) != 256 {
					t.Fatal(name)
				}
				process(name, rows)
			}
		}
	}
	results.save(onRoot + "tables/")
}

// Literal counts can be compared fairly with other strings of the same
// length. Do not split UTF-8 in the middle of a character, or cross windows.
func phraseRanks(b pgTables, texts []string, size int) {
	counts := map[string]uint32{}
	for _, s := range texts {
		var pos [66]int
		n := 0
		for j := range s {
			pos[n] = j
			n++
		}
		pos[n] = len(s)
		for j := 0; j+size <= n; j++ {
			counts[s[pos[j]:pos[j+size]]]++
		}
	}
	hist := map[uint32]int{}
	for _, c := range counts {
		hist[c]++
	}
	for _, p := range phraseList {
		if len([]rune(p)) != size {
			continue
		}
		more := 0
		for v, n := range hist {
			if v > counts[p] {
				more += n
			}
		}
		b.line("ranks", "%s,%d,%d,%d,%d,%d", p, size, counts[p], more+1, hist[counts[p]], len(counts))
		fmt.Println(p, counts[p], more+1, hist[counts[p]], len(counts))
	}
}

func TestRepSizeRanks(t *testing.T) {
	if os.Getenv("ONSET_RANKS") != "1" {
		t.Skip("ONSET_RANKS=1")
	}
	t.Chdir("../..")
	c := pgCodec(t)
	var texts []string
	var chunks [2]map[string]int
	pieces := []string{"1990", "1990年", "1990年代", "1990年代に", "1990年代には", "年代には、", "年には、", "####年代には、", "####年には、"}
	for source, seq := range pgRead(t, c, "train") {
		chunks[source] = map[string]int{}
		for _, s := range seq {
			text := pgText(c, s)
			texts = append(texts, text)
			a := []rune(text)
			for j, v := range a {
				if v >= '0' && v <= '9' {
					a[j] = '#'
				} else if v == '#' {
					a[j] = '_'
				}
			}
			masked := string(a)
			for _, pattern := range pieces {
				raw := text
				if pattern[0] == '#' {
					raw = masked
				}
				for len(raw) > 0 {
					i := strings.Index(raw, pattern)
					if i < 0 {
						break
					}
					chunks[source][pattern]++
					raw = raw[i+1:]
				}
			}
		}
	}
	b := pgTables{}
	b.line("fragments", "literal_or_digits,wiki,book,both")
	for _, p := range pieces {
		a, z := chunks[0][p], chunks[1][p]
		b.line("fragments", "%s,%d,%d,%d", p, a, z, a+z)
	}
	fmt.Print(b["fragments"].String())
	b.line("ranks", "phrase,length,hits,rank,tied,distinct")
	for _, size := range []int{3, 4, 5, 7, 9} {
		phraseRanks(b, texts, size)
	}
	b.save(onRoot + "tables/")
}

// Changing the starting character of the same periodic loop should not
// produce a second pattern. This does not conflate spelling or punctuation.
func phraseKey(a []rune) string {
	key := string(a)
	for i := 1; i < len(a); i++ {
		key = min(key, string(a[i:])+string(a[:i]))
	}
	return key
}
func TestRepSizePatterns(t *testing.T) {
	key := os.Getenv("ONSET_PATTERNS")
	if key == "" {
		t.Skip("ONSET_PATTERNS=42 or all")
	}
	t.Chdir("../..")
	b := pgTables{}
	b.line("patterns", "model,rank,period,unit,first_events,all_events,wiki,book,source,source_index,observed_example")
	b.line("concentration", "model,n,events,distinct,single,top1,top3,top3_pct")
	for _, seed := range pgSeeds {
		if key != "all" && key != fmt.Sprint(seed) {
			continue
		}
		for _, arm := range onArms {
			name := pgName(arm, seed)
			raw := pgCSV(t, pgRoot+name+"-local.csv", 6)
			var keys []string
			starts := map[string][]int{}
			periodCount := 0
			for i, v := range raw {
				if v[2] != "greedy" {
					continue
				}
				a := []rune(v[5])[:48]
				e := onFirst(a)
				if e.Finish == 0 {
					continue
				}
				k := phraseKey(a[e.Start-1 : e.Repeat-1])
				if starts[k] == nil {
					keys = append(keys, k)
				}
				starts[k] = append(starts[k], i)
				periodCount++
			}
			slices.SortStableFunc(keys, func(a, b string) int { return len(starts[b]) - len(starts[a]) })
			top3, single := 0, 0
			found := map[string]bool{}
			for j, k := range keys {
				cases := starts[k]
				if j < 3 {
					top3 += len(cases)
				}
				w := len([]rune(k))
				if w == 1 {
					single += len(cases)
				}
				wiki := 0
				for _, idx := range cases {
					wiki += qBool(raw[idx][0] == "Wiki")
				}
				at := cases[0]
				r := []rune(raw[at][5])[:48]
				e := onFirst(r)
				unit := string(r[e.Start-1 : e.Repeat-1])
				for _, q := range phraseList {
					if phraseKey([]rune(q)) != k {
						continue
					}
					for _, idx := range cases {
						if strings.Contains(string([]rune(raw[idx][5])[:48]), strings.Repeat(q, 3)) {
							unit = q
							at = idx
							found[q] = true
							break
						}
					}
				}
				example := strings.Repeat(unit, max(3, 6/w))
				if !strings.Contains(string([]rune(raw[at][5])[:48]), example) {
					t.Fatal(name, j, unit)
				}
				b.line("patterns", "%s,%d,%d,%s,%d,%d,%d,%d,%s,%s,%s", name, j+1, w, sbField(unit), len(cases), periodCount, wiki, len(cases)-wiki, raw[at][0], raw[at][1], sbField(example))
			}
			if name == "Target-42" && len(found) != len(phraseList) {
				t.Fatal("literal examples", found)
			}
			b.line("concentration", "%s,256,%d,%d,%d,%d,%d,%.6f", name, periodCount, len(keys), single, len(starts[keys[0]]), top3, pgPct(top3, periodCount))
		}
	}
	b.save(onRoot + "tables/")
	fmt.Print(b["concentration"].String())
}
