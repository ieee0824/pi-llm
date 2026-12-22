//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"math"
	"os"
	"slices"
	"testing"
)

func sbAggregate(t *testing.T, b pgTables, src, name string) {
	marks := pgCSV(t, src+name+"-marks.csv", 17)
	control := pgCSV(t, src+name+"-contexts.csv", 10)
	if len(marks) != 256 || len(control) != 598 {
		t.Fatal(name, "incomplete probe")
	}
	for doc := range 3 {
		source := []string{"Wiki", "Book", "both"}[doc]
		for j, word := range phraseList[:2] {
			var count, wins int
			var prob [8]float64
			var best [6]int
			for i, r := range marks {
				if pgDocs[i/128] != r[0] || qInt(r[1]) < 256 || r[2] != phraseList[i%2] || i%2 == 1 && (r[1] != marks[i-1][1] || !slices.Equal(r[5:7], marks[i-1][5:7])) {
					t.Fatal("marks", name, i)
				}
				if r[2] != word || doc != 2 && source != r[0] {
					continue
				}
				count++
				wins += qBool(qFloat(r[3]) < qFloat(r[4]))
				for i := range prob {
					prob[i] += qFloat(r[i+3])
				}
				for i := range best {
					best[i] += qInt(r[i+11])
				}
			}
			if count != 64 && count != 128 {
				t.Fatal("pairs")
			}
			for i := range prob {
				prob[i] /= float64(count)
			}
			d := prob[1] - prob[0]
			b.line("punctuation", "%s,%s,%s,%d,%d,%.8f,%.8f,%.8f,%.8f,%t", name, source, word, count, wins, prob[0], prob[1], d, math.Exp2(d), d >= 1 && wins*2 > count)
			for n := range 3 {
				b.line("forced", "%s,%s,%s,%d,%d,%.8f,%.8f,%d,%d", name, source, word, n, count, prob[2+2*n], prob[3+2*n], best[2*n], best[2*n+1])
			}
			for pos, l := range sbPositions {
				var sum, bits float64
				var n, gold, top, correct int
				for _, r := range control {
					if word != r[2] || doc != 2 && source != r[0] {
						continue
					}
					k := slices.Index(sbPositions[:4], r[4])
					if k < 0 {
						t.Fatal(r)
					}
					if !sbIncludes(pos, k) {
						continue
					}
					n++
					gold += qInt(r[5])
					top += qInt(r[6])
					sum += qFloat(r[7])
					correct += qInt(r[8])
					bits += qFloat(r[9])
				}
				if doc == 2 && l == "all" && (n != []int{125, 473}[j] || gold != []int{3, 1}[j]) {
					t.Fatal("history labels", word, n, gold)
				}
				if n == 0 {
					continue
				}
				b.line("teacher", "%s,%s,%s,%s,%d,%d,%d,%.8f,%.8f,%d,%.8f", name, source, word, l, n, gold, top, pgPct(top, n), sum*100/float64(n), correct, bits/float64(n))
			}
		}
	}
}

func TestRepPositionSummary(t *testing.T) {
	key := os.Getenv("ONSET_CONTEXTS")
	if key == "" {
		t.Skip("ONSET_CONTEXTS=all, archive or seed")
	}
	t.Chdir("../..")
	root := onRoot
	if key == "archive" {
		root = onArchive + "runs/"
	}
	b := pgTables{}
	b.line("punctuation", "arm,source,phrase,pairs,stop_more_likely,stop_mean_bits,comma_mean_bits,comma_minus_stop,geometric_prob_ratio,criterion")
	b.line("forced", "arm,source,phrase,forced_occurrences,pairs,stop_mean_p_so,comma_mean_p_so,stop_so_top,comma_so_top")
	b.line("teacher", "arm,source,phrase,position,contexts,gold_so,top_so,top_pct,p_so_pct,correct,mean_gold_bits")
	num := 0
	for _, s := range pgSeeds {
		if key == "all" || key == "archive" || key == fmt.Sprint(s) {
			sbAggregate(t, b, root, pgName("Target", s))
			num++
		}
	}
	if num == 0 {
		t.Fatal("no model")
	}
	if key == "archive" {
		for file, out := range b {
			data, e := os.ReadFile(onArchive + file + ".csv")
			mustWiki(e)
			if string(data) != out.String() {
				t.Fatal("wrong archived table", file)
			}
		}
	} else {
		b.save(onRoot + "tables/")
	}
	fmt.Print(b["punctuation"].String())
}
