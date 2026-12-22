package train

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

var namesMixPlans = []string{"Full", "Long", "Book", "Wiki"}

func namesMixTrace(t *testing.T, root, key string) {
	t.Helper()
	rows := fitCSV(t, root+key+"-train.csv")
	step := namesSteps
	var elapsed float64
	for i, r := range rows {
		n := qInt(r[1])
		delta := n - step
		if len(r) != 9 || r[0] != key || delta <= 0 || delta%4 != 0 || qFloat(r[8]) <= elapsed || i == 0 && delta != 8 || i > 0 && n%128 != 0 {
			t.Fatal("invalid training trace", key, i, r)
		}
		for j, weight := range []int{3, 1} {
			index := 2 + 3*j
			count := qInt(r[index])
			if count != weight*delta/4*44 || qFloat(r[index+1]) <= 0 || qInt(r[index+2]) < 0 || qInt(r[index+2]) > count {
				t.Fatal("target budget", key, i, r)
			}
		}
		step, elapsed = n, qFloat(r[8])
	}
	if step != 2*namesSteps || len(rows) != 1+namesSteps/128 {
		t.Fatal("incomplete mix", key)
	}
}

// score [mean, min, max, sample sd] over independent training runs.
// The same held-out documents are re-used across seeds.
func namesDescribe(values []float64) [4]float64 {
	var mean, sd float64
	for _, v := range values {
		mean += v
	}
	mean /= float64(len(values))
	for _, v := range values {
		sd += (v - mean) * (v - mean)
	}
	return [4]float64{mean, slices.Min(values), slices.Max(values), math.Sqrt(sd / float64(max(1, len(values)-1)))}
}

func namesTextSummary(t *testing.T, root string) {
	t.Helper()
	var scores, avg strings.Builder
	fmt.Fprintln(&scores, "arm,corpus,n,bits,bpc,hits,accuracy_pct")
	fmt.Fprintln(&avg, "arm,corpus,runs,targets_per_run,mean_bpc,min_bpc,max_bpc,sd_bpc,mean_accuracy_pct,min_accuracy_pct,max_accuracy_pct,sd_pp")
	source := map[string]string{}
	documents := map[string]map[string]bool{}
	for _, plan := range append([]string{"Base"}, namesMixPlans...) {
		var bpc, accuracy [2][]float64
		for _, key := range qRuns(plan) {
			if plan == "Book" || plan == "Wiki" {
				namesMixTrace(t, root, key)
			}
			rows := fitCSV(t, root+key+"-prose.csv")
			if len(rows) != 2*wikiTestSamples {
				t.Fatal("wrong number of excerpts", key, len(rows))
			}
			for i, kind := range []string{"Wiki", "Book"} {
				hits, n := 0, 0
				var bits float64
				for j, r := range rows[i*wikiTestSamples : (i+1)*wikiTestSamples] {
					if len(r) != 8 || r[0] != key || r[1] != kind || qInt(r[2]) != j || qInt(r[7]) != wikiTargetRunes || qFloat(r[5]) < 0 || qInt(r[6]) < 0 || qInt(r[6]) > wikiTargetRunes {
						t.Fatal("invalid prose score", key, r)
					}
					id := kind + "-" + r[2]
					src := r[3] + "@" + r[4]
					if key == "Base" {
						source[id] = src
						if documents[kind] == nil {
							documents[kind] = map[string]bool{}
						}
						documents[kind][r[3]] = true
					}
					if source[id] != src {
						t.Fatal("different passages for different runs", key, id)
					}
					n += qInt(r[7])
					bits += qFloat(r[5])
					hits += qInt(r[6])
				}
				loss, acc := bits/float64(n), 100*float64(hits)/float64(n)
				bpc[i] = append(bpc[i], loss)
				accuracy[i] = append(accuracy[i], acc)
				fmt.Fprintf(&scores, "%s,%s,%d,%.8f,%.7f,%d,%.5f\n", key, kind, n, bits, loss, hits, acc)
			}
		}
		for i, kind := range []string{"Wiki", "Book"} {
			fmt.Fprintf(&avg, "%s,%s,%d,%d", plan, kind, len(bpc[i]), wikiTargetRunes*wikiTestSamples)
			for _, v := range [][]float64{bpc[i], accuracy[i]} {
				for _, q := range namesDescribe(v) {
					fmt.Fprintf(&avg, ",%.6f", q)
				}
			}
			fmt.Fprintln(&avg)
		}
	}
	if len(documents["Wiki"]) != wikiTestSamples || len(documents["Book"]) != 31 {
		t.Fatal("held-out source IDs")
	}
	namesSaveTable(t, root, "prose", scores.String())
	namesSaveTable(t, root, "prose-overview", avg.String())
	fmt.Print(avg.String())
}

func TestRailWikiSummary(t *testing.T) {
	t.Chdir("../..")
	root := namesTextArchive
	if os.Getenv("RN_WIKI_SUMMARY") == "build" {
		root = namesTextRoot
	}
	namesSummarize(t, root, namesMixPlans, []string{"reserve", "test"})
	namesTextSummary(t, root)
	namesMixPairs(t, root)
}

// Keep both directions of change. Two runs can have equal total accuracy
// while succeeding on different people. Do not pool repeated seeds as
// independent test subjects.
type namesChanges struct{ gained, lost int }

func (v *namesChanges) record(now, before bool) {
	v.gained += qBool(now && !before)
	v.lost += qBool(!now && before)
}

func namesChanged(groups []qGroup, now, before [][4]namesRow) (single, four namesChanges) {
	for i, g := range groups {
		allNow, allBefore := true, true
		for j := range 4 {
			want := g.answer(j) + namesStop
			hit, old := now[i][j].out == want, before[i][j].out == want
			single.record(hit, old)
			allNow, allBefore = allNow && hit, allBefore && old
		}
		four.record(allNow, allBefore)
	}
	return
}

func namesMixPairs(t *testing.T, root string) {
	t.Helper()
	var rows strings.Builder
	fmt.Fprintln(&rows, "arm,reference,seed,reserve_e_questions,gained,lost,exact_delta_pp,reserve_e_groups,gained_four,lost_four,four_delta_pp,windows_per_corpus,wiki_lower_loss,wiki_bpc_reduction,book_lower_loss,book_bpc_reduction")
	data := namesPairs()
	groups := data.groups("reserve", "E")
	for _, seed := range qSeeds {
		scores := map[string][][4]namesRow{}
		windows := map[string][][]string{}
		for _, arm := range namesMixPlans {
			key := fmt.Sprintf("%s-%d", arm, seed)
			scores[arm] = namesRead(t, namesScoreRoot(root, arm, "reserve"), key, "reserve", data)["E"]
			// The preceding prose summary checks source ID, offset and
			// length across all arms and seeds before we compare rows.
			windows[arm] = fitCSV(t, root+key+"-prose.csv")
		}
		for _, pair := range [][2]string{{"Long", "Full"}, {"Book", "Long"}, {"Wiki", "Long"}, {"Wiki", "Book"}} {
			a, b := pair[0], pair[1]
			fmt.Fprintf(&rows, "%s,%s,%d", a, b, seed)
			s, f := namesChanged(groups, scores[a], scores[b])
			for i, change := range []namesChanges{s, f} {
				n := len(groups) * (4 - 3*i)
				fmt.Fprintf(&rows, ",%d,%d,%d,%.6f", n, change.gained, change.lost, 100*float64(change.gained-change.lost)/float64(n))
			}
			fmt.Fprintf(&rows, ",%d", wikiTestSamples)
			for i := range 2 {
				lower, diff := 0, 0.
				for j := range wikiTestSamples {
					index := i*wikiTestSamples + j
					v := qFloat(windows[b][index][5]) - qFloat(windows[a][index][5])
					lower += qBool(v > 0)
					diff += v
				}
				fmt.Fprintf(&rows, ",%d,%.8f", lower, diff/float64(wikiTestSamples*wikiTargetRunes))
			}
			fmt.Fprintln(&rows)
		}
	}
	namesSaveTable(t, root, "comparisons", rows.String())
}

func TestRailWikiChanges(t *testing.T) {
	groups := namesPairs().groups("reserve", "E")[:3]
	var now, before [3][4]namesRow
	for i, g := range groups {
		for j := range 4 {
			want := namesRow{out: g.answer(j) + namesStop}
			if i == 0 || i == 1 && j == 0 {
				now[i][j] = want
			}
			if i == 1 || i == 2 {
				before[i][j] = want
			}
		}
	}
	s, f := namesChanged(groups, now[:], before[:])
	if s != (namesChanges{4, 7}) || f != (namesChanges{1, 2}) {
		t.Fatal("paired gains and losses", s, f)
	}
}

const (
	namesLossFlag      = .002
	namesParityColumns = "arm,part,n,labels,max_bits_error,first_differences,exact_differences,choice_differences,loss_flags"
	namesFlagColumns   = "arm,part,group,row,alternative,position,cpu,cpu_full,metal,metal_rescored,max_logit_error"
)

// Retain the individual checks as well as a combined table. Count
// disagreements explicitly even if the underlying loss error is small.
func TestRailNamesParitySummary(t *testing.T) {
	t.Chdir("../..")
	root, prose := namesArchive, namesTextArchive
	if os.Getenv("RN_PARITY_SUMMARY") == "build" {
		root, prose = namesRoot, namesTextRoot
	}
	var check, text, flags strings.Builder
	fmt.Fprintln(&check, namesParityColumns)
	fmt.Fprintln(&flags, namesFlagColumns)
	fmt.Fprintln(&text, "arm,corpus,n,max_window_bits_diff,window_hit_count_differences")
	for _, arm := range []string{"Base", "QVWide", "Full", "Long", "Book", "Wiki"} {
		for _, key := range qRuns(arm) {
			for _, part := range []string{"test", "reserve"} {
				if part == "reserve" && (arm == "Base" || arm == "QVWide") {
					continue
				}
				folder := root
				if part == "reserve" || arm == "Wiki" || arm == "Book" {
					folder = namesScoreRoot(prose, arm, part)
				}
				rows := fitCSV(t, folder+key+"-"+part+"-parity.csv")
				n, labels := 3872, 17760
				if part == "reserve" {
					n, labels = 3392, 16320
				}
				if len(rows) != 1 || len(rows[0]) != 9 {
					t.Fatal("parity row count", key, part)
				}
				r := rows[0]
				if r[0] != key || r[1] != part || qInt(r[2]) != n || qInt(r[3]) != labels || qFloat(r[4]) < 0 || qFloat(r[4]) >= .01 {
					t.Fatal("parity", r)
				}
				for _, v := range r[5:8] {
					if qInt(v) < 0 || qInt(v) > n {
						t.Fatal("bad discrepancy count", r)
					}
				}
				count := qInt(r[8])
				if count < 0 || count > labels || (count > 0) != (qFloat(r[4]) >= namesLossFlag) {
					t.Fatal("flag count", r)
				}
				if count > 0 {
					details := fitCSV(t, folder+key+"-"+part+"-flags.csv")
					var biggest float64
					for _, d := range details {
						if len(d) != 11 || d[0] != key || d[1] != part || math.Abs(qFloat(d[6])-qFloat(d[7])) >= .0001 || math.Abs(qFloat(d[8])-qFloat(d[9])) >= .0001 {
							t.Fatal("bad independent loss check", d)
						}
						diff := math.Abs(qFloat(d[6]) - qFloat(d[8]))
						if diff < namesLossFlag-1e-9 {
							t.Fatal("spurious flag", d)
						}
						biggest = max(biggest, diff)
						fmt.Fprintln(&flags, strings.Join(d, ","))
					}
					if len(details) != count || math.Abs(biggest-qFloat(r[4])) > 2e-9 {
						t.Fatal("inconsistent loss flags", r)
					}
				}
				fmt.Fprintln(&check, strings.Join(r, ","))
			}
			if arm == "QVWide" {
				continue
			}
			rows := fitCSV(t, prose+key+"-prose-parity.csv")
			if len(rows) != 2 {
				t.Fatal("missing prose parity", key)
			}
			for i, r := range rows {
				if len(r) != 5 || r[0] != key || r[1] != []string{"Wiki", "Book"}[i] || qInt(r[2]) != wikiTestSamples*wikiTargetRunes || qFloat(r[3]) < 0 || qFloat(r[3]) >= .01 || qInt(r[4]) < 0 || qInt(r[4]) > wikiTestSamples {
					t.Fatal("prose parity", key, r)
				}
				fmt.Fprintln(&text, strings.Join(r, ","))
			}
		}
	}
	namesSaveTable(t, prose, "parity", check.String())
	namesSaveTable(t, prose, "prose-parity", text.String())
	namesSaveTable(t, prose, "flags", flags.String())
}
