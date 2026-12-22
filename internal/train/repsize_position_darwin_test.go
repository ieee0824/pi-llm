//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

var sbPositions = []string{"fragment", "sentence", "comma", "else", "noninitial", "known", "all"}

func sbClass(ch rune) int {
	if strings.ContainsRune("。！？!?", ch) {
		return 1
	}
	if ch == '、' {
		return 2
	}
	return 3
}
func sbIncludes(which, pos int) bool {
	return which == pos || which == 4 && pos >= 2 || which == 5 && pos >= 1 || which == 6
}

type sbCount struct {
	positions, hits, restart int
	next                     [3]map[string]int
}

func (v *sbCount) add(rest []rune, first rune) {
	v.hits++
	if len(rest) > 0 && rest[0] == first {
		v.restart++
	}
	for i, n := range []int{1, 2, 4} {
		if len(rest) < n {
			continue
		}
		if v.next[i] == nil {
			v.next[i] = map[string]int{}
		}
		v.next[i][string(rest[:n])]++
	}
}
func sbField(s string) string { return "\"" + strings.ReplaceAll(s, "\"", "\"\"") + "\"" }
func (v *sbCount) emit(b pgTables, id string) {
	for i, x := range v.next {
		n, once, best, k := 0, 0, 0, ""
		for j, w := range x {
			n += w
			once += qBool(w == 1)
			if w > best || w == best && j < k {
				k = j
				best = w
			}
		}
		b.line("following", "%s,%d,%d,%d,%d,%s,%d,%s", id, 1<<i, n, len(x), once, sbField(k), best, onAvg(best*100, n))
		if i == 0 {
			b.line("position", "%s,%d,%d,%s,%d,%d,%s", id, v.positions, v.hits, onAvg(v.hits*1000000, v.positions), n, v.restart, onAvg(v.restart*100, n))
		}
	}
}

func TestRepPositionCorpus(t *testing.T) {
	selected := os.Getenv("ONSET_POSITION")
	if selected == "" {
		t.Skip("ONSET_POSITION=42 or all")
	}
	t.Chdir("../..")
	b := pgTables{}
	b.line("position", "model,doc,phrase,position,slots,hits,per_million_slots,with_next,same_initial,same_initial_pct")
	b.line("following", "model,doc,phrase,position,width,examples,distinct,once,most_common,frequency,share_pct")
	c := pgCodec(t)
	train := pgRead(t, c, "train")
	var rows [2][][]rune
	for i, source := range train {
		for _, v := range source {
			rows[i] = append(rows[i], []rune(pgText(c, v)))
		}
	}
	for _, word := range phraseList {
		q := []rune(word)
		n := len(q)
		var bins [3][7]sbCount
		for source, a := range rows {
			for _, s := range a {
				for j := 0; j+n <= len(s); j++ {
					pos := 0
					if j > 0 {
						pos = sbClass(s[j-1])
					}
					ok := s[j] == q[0] && slices.Equal(s[j:j+n], q)
					for _, d := range []int{source, 2} {
						z := &bins[d][pos]
						z.positions++
						if ok {
							z.add(s[j+n:], q[0])
						}
					}
				}
			}
		}
		for d, doc := range []string{"Wiki", "Book", "both"} {
			for j, k := range sbPositions {
				v := &bins[d][j]
				if j >= 4 {
					for l := range 4 {
						if !sbIncludes(j, l) {
							continue
						}
						a := &bins[d][l]
						v.positions += a.positions
						v.hits += a.hits
						v.restart += a.restart
						for z, x := range a.next {
							if v.next[z] == nil {
								v.next[z] = map[string]int{}
							}
							for w, n := range x {
								v.next[z][w] += n
							}
						}
					}
				}
				v.emit(b, "train,"+doc+","+word+","+k)
			}
		}
	}
	b.line("first_occurrence", "model,doc,phrase,n,seen,at_first,after_terminal,after_comma,in_text,with_next,same_initial,same_pct,doubled")
	for _, seed := range pgSeeds {
		if selected != "all" && selected != fmt.Sprint(seed) {
			continue
		}
		name := pgName("Target", seed)
		x := pgCSV(t, pgRoot+name+"-local.csv", 6)
		if len(x) != 512 {
			t.Fatal("samples")
		}
		for _, word := range phraseList {
			q := []rune(word)
			for d, doc := range []string{"Wiki", "Book", "both"} {
				count, seen, start, next, restart, doubled := 0, 0, 0, 0, 0, 0
				var hist [4]int
				for i, r := range x {
					if i%2 != 0 || d < 2 && i/256 != d {
						continue
					}
					if r[2] != "greedy" {
						t.Fatal("policy")
					}
					count++
					y := []rune(r[5])[:48]
					for j := 0; j+len(q) <= len(y); j++ {
						if !slices.Equal(y[j:j+len(q)], q) {
							continue
						}
						seen++
						start += qBool(j == 0)
						z := []rune(r[4])[15]
						if j > 0 {
							z = y[j-1]
						}
						hist[sbClass(z)]++
						end := j + len(q)
						if end < len(y) {
							next++
							restart += qBool(y[end] == q[0])
							doubled += qBool(len(y)-end >= len(q) && slices.Equal(y[end:end+len(q)], q))
						}
						break
					}
				}
				b.line("first_occurrence", "%s,%s,%s,%d,%d,%d,%d,%d,%d,%d,%d,%s,%d", name, doc, word, count, seen, start, hist[1], hist[2], hist[3], next, restart, onAvg(100*restart, next), doubled)
			}
		}
	}
	b.save(onRoot + "tables/")
}
