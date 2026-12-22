package train

import (
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
)

func loopMatches(set string) func(string) bool {
	switch set {
	case "fresh64":
		return func(s string) bool { return s == "direct64" || s == "reverse64" }
	case "fresh0":
		return func(s string) bool { return s == "direct0" || s == "reverse0" }
	}
	return func(s string) bool { return s == set }
}

type loopScenes [4][16]float64

// Keep all eight trials of a scene together when bootstrapping a
// difference. Average over paired training orders before resampling.
func loopDifference(left, right []loopScenes) (float64, float64, float64) {
	if len(left) == 0 || len(left) != len(right) {
		panic("unpaired estimates")
	}
	var diff loopScenes
	var sum float64
	for i := range left {
		for j, d := range left[i] {
			for k, x := range d {
				v := (x - right[i][j][k]) * 100 / (512 * float64(len(left)))
				diff[j][k] += v
				sum += v
			}
		}
	}
	rng := rand.New(rand.NewPCG(20261221, 42))
	values := make([]float64, 10000)
	for i := range values {
		for _, d := range diff {
			for range d {
				values[i] += d[rng.IntN(len(d))]
			}
		}
	}
	slices.Sort(values)
	return sum, values[250], values[9749]
}

func loopPassed(x fitStats) bool {
	return x.n == 64 && x.pct() >= 70 && x.both >= 32 && x.byOrder[0].hits >= .6*64 && x.byOrder[1].hits >= .6*64
}

func loopTally(t *testing.T, arm string, s map[string]railScore, rows []railPair, diag *strings.Builder) loopScenes {
	var scene loopScenes
	for j, d := range railTasks {
		var askBoth, askSame, orderBoth, orderSame, allEight int
		for i, r := range rows {
			if r.Task != d.name || r.Condition != "direct64" || r.Form != 1 {
				continue
			}
			// first/last question x direct/reverse word order x correct term.
			var point [2][2][2]float64
			for order := range 2 {
				for form := range 2 {
					p := rows[i+order*256+form]
					if p.End != r.End || p.Task != d.name || p.Scene != r.Scene || p.Form != form+1 || p.Condition != []string{"direct64", "reverse64"}[order] {
						t.Fatal("scene mismatch", p)
					}
					score := s[p.id()]
					for side := range 2 {
						b := score.Bits[side]
						v := railWin(b[1-side] - b[side])
						point[order][form][side] = v
						scene[j][r.Scene-1] += v
					}
				}
			}
			if scene[j][r.Scene-1] == 8 {
				allEight++
			}
			for version := range 2 {
				for side := range 2 {
					// Switching query alone reverses the correct term. Switching
					// clause order alone preserves it but changes the form index.
					x, y := point[version][0][side], point[version][1][1-side]
					if x == 1 && y == 1 {
						askBoth++
					}
					if x+y == 1 && x != 0.5 {
						askSame++
					}
					u, v := point[0][version][side], point[1][1-version][side]
					if u == 1 && v == 1 {
						orderBoth++
					}
					if u == v && u != .5 {
						orderSame++
					}
				}
			}
		}
		fmt.Fprintf(diag, "%s,%s,64,%d,%d,%d,%d,%d\n", arm, d.name, askBoth, askSame, orderBoth, orderSame, allEight)
	}
	return scene
}

func TestRailLoopSummary(t *testing.T) {
	t.Chdir("../..")
	root := loopArchive
	names := os.Getenv("LOOP_SUMMARY")
	if names != "" {
		root = loopRoot
	} else {
		names = "all"
	}
	arms := selectedLoops(t, names)
	rows := loopProbes()
	var report, language, diagnosis, intervals, decision, flips strings.Builder
	fmt.Fprintln(&flips, "from,to,trials,both_correct,gained,lost,both_wrong,any_tie")
	choices := map[string][]float64{}
	fmt.Fprintln(&report, "arm,condition,task,pairs,points,accuracy_pct,both,opposite,same,tie,initial_points,kept,react,up,earlier_answer_pct,later_answer_pct,groups,all_four,both_directions,later_bias,earlier_bias")
	fmt.Fprintln(&language, "arm,tokens,bits_per_token,correct,accuracy_pct,generated_correct,generated_opposite,generated_other,repeated_triples,triples")
	fmt.Fprintln(&diagnosis, "arm,task,pairs,query_both,query_same_term,rephrase_both,rephrase_same_term,all_eight")
	fmt.Fprintln(&intervals, "left,right,paired_orders,accuracy_difference_pp,lower,upper")
	fmt.Fprintln(&decision, "arm,accuracy_pct,points,both,all_four,passed_domains,passed,immediate_pct,old_transfer_pct,old_reverse_query_pct,old_fixed_query_pct")
	scenes := map[string]loopScenes{}
	for _, a := range arms {
		id := a.name
		s := readRail(t, root+id+"-scores.csv", len(rows))
		if id == "A" || id == "W1-42" {
			prev := "A"
			if id != "A" {
				prev = "D"
			}
			old := readRail(t, fitArchive+prev+"-scores.csv", len(fitProbes()))
			n := 0
			for k, z := range s {
				if x, ok := old[k]; ok {
					n++
					if x != z {
						t.Fatalf("baseline changed %s %s %v %v", id, k, x, z)
					}
				}
			}
			if n != 512 {
				t.Fatal("old intersection", n)
			}
		}
		fitLanguageFor(t, root, id, &language, rows)
		scenes[id] = loopTally(t, id, s, rows, &diagnosis)
		for _, p := range rows {
			if p.Condition != "direct64" && p.Condition != "reverse64" {
				continue
			}
			for side, b := range s[p.id()].Bits {
				choices[id] = append(choices[id], railWin(b[1-side]-b[side]))
			}
		}
		all := map[string]fitStats{}
		passed := 0
		for _, cond := range []string{"fresh64", "fresh0", "direct64", "reverse64", "direct0", "reverse0", "new64", "ask64", "gap64"} {
			for _, task := range []string{"all", "所有", "移動", "時間", "因果"} {
				x := fitSumWhere(t, rows, s, task, loopMatches(cond))
				x.write(&report, id, cond, task)
				if task == "all" {
					all[cond] = x
				} else if cond == "fresh64" && loopPassed(x) {
					passed++
				}
			}
		}
		main := all["fresh64"]
		var points float64
		for _, task := range scenes[id] {
			for _, v := range task {
				points += v
			}
		}
		if points != main.hits || main.n != 256 || main.groups != 128 || main.byOrder[0].n != 128 || main.byOrder[1].n != 128 {
			t.Fatal("count mismatch", main)
		}
		line := fmt.Sprintf("%s,%.4f,%.1f,%d,%d,%d,%t,%.4f,%.4f,%.4f,%.4f", id, main.pct(), points, main.both, main.solved, passed, passed >= 3 && main.solved >= 64, all["fresh0"].pct(), all["new64"].pct(), all["ask64"].pct(), all["gap64"].pct())
		fmt.Println(line)
		fmt.Fprintln(&decision, line)
	}
	compare := func(left, right string, ids [][2]string) {
		var l, r []loopScenes
		for _, p := range ids {
			x, xok := scenes[p[0]]
			y, yok := scenes[p[1]]
			if !xok || !yok {
				return
			}
			l = append(l, x)
			r = append(r, y)
		}
		var both, gain, loss, wrong, tied int
		for _, p := range ids {
			for i, now := range choices[p[0]] {
				before := choices[p[1]][i]
				switch {
				case now == .5 || before == .5:
					tied++
				case now > before:
					gain++
				case now < before:
					loss++
				case now == 0:
					wrong++
				default:
					both++
				}
			}
		}
		if both+gain+loss+wrong+tied != 512*len(ids) {
			t.Fatal(left, right)
		}
		fmt.Fprintf(&flips, "%s,%s,%d,%d,%d,%d,%d,%d\n", right, left, 512*len(ids), both, gain, loss, wrong, tied)
		v, lo, hi := loopDifference(l, r)
		fmt.Fprintf(&intervals, "%s,%s,%d,%.6f,%.6f,%.6f\n", left, right, len(ids), v, lo, hi)
	}
	for _, p := range [][2]string{{"A-W2", "A"}, {"A-W3", "A-W2"}, {"A-W3", "A"}, {"A-M2", "A"}, {"D-W2", "W1-42"}, {"D-M2", "W1-42"}, {"W2-42", "D-W2"}, {"M2-42", "D-M2"}, {"W2-42", "W2-off"}} {
		compare(p[0], p[1], [][2]string{p})
	}
	for _, plan := range []pixelLoop{"W2", "M2"} {
		var pairs [][2]string
		for _, seed := range []int{42, 77, 123} {
			x, y := loopKey(plan, seed), loopKey("", seed)
			pair := [2]string{x, y}
			compare(x, y, [][2]string{pair})
			pairs = append(pairs, pair)
		}
		compare(string(plan), "W1", pairs)
	}
	for k, b := range map[string]*strings.Builder{"summary": &report, "language": &language, "diagnosis": &diagnosis, "diff": &intervals, "decision": &decision, "flips": &flips} {
		path := root + k + ".csv"
		if root == loopRoot {
			if e := os.WriteFile(path, []byte(b.String()), 0644); e != nil {
				t.Fatal(e)
			}
		} else if v, e := os.ReadFile(path); e != nil || string(v) != b.String() {
			t.Fatal("replay failed", k, e)
		}
	}
}
