//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"os"
	"testing"
)

// Retrospective check. Only use saved completion digests. No retraining,
// new thresholds, or dependence on the local corpus or private weights.
func TestRepetitionStoryPairs(t *testing.T) {
	mode := os.Getenv("REP_SWAPS")
	if mode == "" {
		t.Skip("REP_SWAPS=archive")
	}
	if mode != "archive" && mode != "write" {
		t.Fatal("expected archive or write")
	}
	t.Chdir("../..")
	scenes := stTests()
	b := pgTables{}
	b.line("swaps", "model,kind,pairs,same_person_flip,same_date_flip,both_right_person,both_right_date,unchanged_both_dates,correct0,correct1,correct2,correct3,correct4")
	for _, arm := range stAnswerArms {
		for _, seed := range pgSeeds {
			v := stLoadEval(t, stArchive+"runs/", arm, seed)
			for d, kind := range stKinds {
				var sameName, sameDay, bothName, bothDay, fixed int
				var histogram [5]int
				for i := 192 * d; i < 192*(d+1); i++ {
					r := v.Cases[i]
					h := scenes[i]
					ok := 0
					for j, a := range r {
						if (ulDigest(h.answer(j)) == a.Hash) != (a.Prefix == 6) {
							t.Fatal(v.Name, i, j, "saved score does not match answer")
						}
						ok += qBool(a.Prefix == 6)
					}
					histogram[ok]++
					unchanged := 0
					for j := range 2 {
						if h.answer(j) == h.answer(j+2) || h.answer(2*j) == h.answer(2*j+1) {
							t.Fatal("not a contrast", i)
						}
						unchanged += qBool(r[j].Hash == r[j+2].Hash)
						sameDay += qBool(r[2*j].Hash == r[2*j+1].Hash)
						bothName += qBool(r[j].Prefix == 6 && r[j+2].Prefix == 6)
						bothDay += qBool(r[2*j].Prefix == 6 && r[2*j+1].Prefix == 6)
					}
					sameName += unchanged
					fixed += qBool(unchanged == 2)
				}
				b.line("swaps", "%s,%s,384,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d", v.Name, kind, sameName, sameDay, bothName, bothDay, fixed, histogram[0], histogram[1], histogram[2], histogram[3], histogram[4])
				if kind == "U" {
					fmt.Printf("%s U same after swapping persons=%d/384 dates=%d/384 both correct=%d,%d distribution=%v\n", v.Name, sameName, sameDay, bothName, bothDay, histogram)
				}
			}
		}
	}
	if mode == "write" {
		b.save(stRoot + "tables/")
		return
	}
	a, e := os.ReadFile(stArchive + "swaps.csv")
	mustWiki(e)
	if string(a) != b["swaps"].String() {
		t.Fatal("archive swaps")
	}
}
