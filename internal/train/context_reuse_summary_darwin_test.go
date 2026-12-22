//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"encoding/csv"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

type crCount struct {
	n, exact, prefix, listed, first, choice, ties, all, allNames, allChoices, alwaysFirst, alwaysSecond int
	odds                                                                                                float64
}

func (z *crCount) add(r [4]crAnswer) {
	z.n++
	e, pre, correct := 0, 0, 0
	picks := [4]bool{}
	for j, v := range r {
		if (v.Exact && !v.Name) || (v.Name && (!v.Listed || !v.First)) || v.Bits < 0 || v.Alt < 0 || !finite(v.Bits+v.Alt) {
			panic("response coding")
		}
		e += qBool(v.Exact)
		pre += qBool(v.Name)
		z.listed += qBool(v.Listed)
		z.first += qBool(v.First)
		correct += qBool(v.Alt > v.Bits)
		z.ties += qBool(v.Alt == v.Bits)
		z.odds += v.Alt - v.Bits
		picks[j] = v.Alt > v.Bits
	}
	z.exact += e
	z.prefix += pre
	z.choice += correct
	z.all += qBool(e == 4)
	z.allNames += qBool(pre == 4)
	z.allChoices += qBool(correct == 4)
	// With X always correct for question 0, choices fixed on one role
	// manifest as the same 0/1 pattern in both versions of the story.
	z.alwaysFirst += qBool(picks == [4]bool{true, false, true, false})
	z.alwaysSecond += qBool(picks == [4]bool{false, true, false, true})
}

var crMeasures = []string{"all4_pct", "exact_pct", "name_pct", "listed_pct", "first_pct", "choice_pct", "all4_names_pct", "all4_choices_pct", "mean_margin_bits"}

func (z crCount) rates() []float64 {
	if z.n < 1 {
		panic("empty subset")
	}
	n := z.n * 4
	return []float64{pgPct(z.all, z.n), pgPct(z.exact, n), pgPct(z.prefix, n), pgPct(z.listed, n), pgPct(z.first, n), pgPct(z.choice, n), pgPct(z.allNames, z.n), pgPct(z.allChoices, z.n), z.odds / float64(n)}
}
func crGroups(t *testing.T, b pgTables, v crEval) map[string][]float64 {
	t.Helper()
	gs := crMaterial(v.Split)
	values := map[string][]float64{}
	for _, section := range []string{"main", "A", "B", "C", "D", "E", "F", "所有", "移動", "時間", "因果"} {
		var row crCount
		for i, g := range gs {
			if section == g.Kind || (g.Kind < "E" && (section == "main" || section == g.Topic)) {
				row.add(v.Results[i])
			}
		}
		if section == "main" && row.n != 256 || section != "main" && row.n != 64 {
			t.Fatal("groups", section, row)
		}
		values[section] = row.rates()
		b.line("answers", "%s,%s,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%s", v.Model, section, row.n, row.n*4, row.all, row.exact, row.prefix, row.listed, row.first, row.choice, row.ties, row.allNames, row.allChoices, row.alwaysFirst, row.alwaysSecond, ulFloats(values[section]))
	}
	return values
}
func crCompare(b pgTables, arm, other string, seeds []int, eval map[string]crEval, acc map[string]map[string][]float64) (float64, bool) {
	gain, drop := 0, 0
	var pp []float64
	for _, s := range seeds {
		a, z := pgName(arm, s), pgName(other, s)
		diff := slices.Clone(acc[a]["main"])
		for i, v := range acc[z]["main"] {
			diff[i] -= v
		}
		gain += qBool(diff[0] > 0)
		drop += qBool(diff[0] < 0)
		pp = append(pp, diff[0])
		add, lost, kept := 0, 0, 0
		for i := range 256 {
			full, prior := true, true
			for j := range 4 {
				full = full && eval[a].Results[i][j].Exact
				prior = prior && eval[z].Results[i][j].Exact
			}
			add += qBool(full && !prior)
			lost += qBool(!full && prior)
			kept += qBool(full && prior)
		}
		if pgPct(add-lost, 256) != diff[0] {
			panic("paired mismatch")
		}
		b.line("contrasts", "%s,%s,%d,%d,%d,%d,%s", arm, other, s, add, lost, kept, ulFloats(diff))
	}
	mean, sd := pgMeanSD(pp)
	status := "inconclusive"
	if len(seeds) < 3 {
		status = "partial"
	} else if mean >= 10 && gain >= 2 {
		status = "supported"
	} else if mean <= -10 && drop >= 2 {
		status = "worse"
	}
	b.line("decision", "%s,%s,%d,%d,%.8f,%.8f,%s", arm, other, gain, drop, mean, sd, status)
	return mean, status == "supported"
}

func crSummary(t *testing.T, root, uldir string, seeds []int) pgTables {
	b := pgTables{}
	b.line("answers", "model,cohort,groups,questions,all4,exact,name_prefix,listed_prefix,first_char,two_choice,ties,all4_names,all4_choices,pick_x,pick_y,%s", strings.Join(crMeasures, ","))
	b.line("contrasts", "model,vs,seed,gained,lost,kept,%s", strings.Join(crMeasures, ","))
	b.line("decision", "model,vs,seeds_higher,seeds_lower,delta_all4_pp,sd,verdict")
	b.line("training", "model,step,natural_n,natural_bpc,answers,answer_bpc,negative_n,wiki_found,book_found,weight_sha256,scene_sha256,state_sha256")
	b.line("overview", "model,cohort,metric,mean,sd")
	b.line("together", "seeds,better,joint_vs_role_any_pp,joint_vs_refresh_any_pp,joint_vs_plain_bpc,joint_vs_plain_accuracy_pp,joint_vs_role_all4_pp,verdict")
	header := strings.Join(ulMeasures, ",")
	b.line("scores", "model,source,n,any,terminal,hits,labels,reused_hits,reused_labels,swap_labels,%s", header)
	b.line("cycles", "model,first_events,distinct_cycles,most_frequent_count")
	b.line("roles", "model,task,pairs,correct_first,both_right,positive_interaction,accuracy_pct,margin_bits")
	b.line("loans", "model,pairs,positive_borrower_interaction,borrower_margin_bits,so_top,so_probability_pct")
	b.line("paired", "model,vs,seed,resolved,induced,both,different_cycles,%s", header)
	b.line("changes", "model,vs,metric,mean,sd")
	b.line("verdict", "model,vs,seeds_lower,seeds_higher,delta_any_pp,delta_bpc,delta_accuracy_pp,verdict")
	rows := map[string][]float64{}
	v := map[string]ulEvaluation{}
	rate := map[string]map[string][]float64{}
	answers := map[string]crEval{}
	arms := append(slices.Clone(ulArms), "Role", "Joint")
	for _, seed := range seeds {
		var prior []ulRun
		for _, arm := range arms {
			name := pgName(arm, seed)
			x := ulParse(t, uldir, name+"-reserve")
			v[name] = x
			base := v[pgName("Base", seed)]
			ulTabulate(t, b, x, base, rows)
			if arm != "Fixed" {
				test := crReadEval(t, root, name, "test")
				if test.Weight != x.Weight {
					t.Fatal("natural and answer model mismatch", name)
				}
				answers[name] = test
				rate[name] = crGroups(t, b, test)
			}
			if arm == "Base" {
				continue
			}
			if slices.Contains(ulArms, arm) {
				r := ulLoadRun(t, uldir, name)
				if r.Weight != x.Weight || r.Original != base.Weight {
					t.Fatal("different origin", name)
				}
				prior = append(prior, r)
				continue
			}
			r := crReadRun(t, root, name)
			if r.Weight != x.Weight || r.Original != base.Weight || r.Order != prior[0].Order || r.Prompts != prior[0].Prompts || (arm == "Joint" && r.Blocks[0].Negative != prior[2].Blocks[0].Negative) {
				t.Fatal("different schedule", name)
			}
			for j, z := range r.Blocks {
				if arm == "Role" && z.Negative != (ulMined{}) || z.Negative.Penalties != 2*(z.Negative.Used[0]+z.Negative.Used[1]) {
					t.Fatal("bad negatives")
				}
				b.line("training", "%s,%d,%d,%.8f,%d,%.8f,%d,%d,%d,%s,%s,%s", name, z.Stop, z.Clean.N, z.Clean.bpc(), r.Answers[j].N, r.Answers[j].bpc(), z.Negative.Penalties, z.Negative.Candidates[0], z.Negative.Candidates[1], r.Weight, r.Scenes, z.State)
			}
		}
		ulPaired(t, prior)
	}
	for j, arm := range arms {
		for _, other := range arms[:j] {
			ulCompare(t, b, rows, v, seeds, arm, other)
		}
		for k, q := range ulMeasures {
			var x []float64
			for _, s := range seeds {
				x = append(x, rows[pgName(arm, s)][k])
			}
			mean, sd := pgMeanSD(x)
			b.line("overview", "%s,reserve,%s,%.8f,%.8f", arm, q, mean, sd)
		}
		if arm == "Fixed" {
			continue
		}
		for _, cohort := range []string{"main", "A", "B", "C", "D", "E", "F", "所有", "移動", "時間", "因果"} {
			for k, q := range crMeasures {
				var x []float64
				for _, s := range seeds {
					x = append(x, rate[pgName(arm, s)][cohort][k])
				}
				mean, sd := pgMeanSD(x)
				b.line("overview", "%s,%s,%s,%.8f,%.8f", arm, cohort, q, mean, sd)
			}
		}
	}
	crCompare(b, "Role", "Plain", seeds, answers, rate)
	_, positive := crCompare(b, "Joint", "Refresh", seeds, answers, rate)
	all4, _ := crCompare(b, "Joint", "Role", seeds, answers, rate)
	diff := func(other string, i int) (float64, int) {
		var ds []float64
		gain := 0
		for _, s := range seeds {
			dx := rows[pgName("Joint", s)][i] - rows[pgName(other, s)][i]
			ds = append(ds, dx)
			gain += qBool(dx < 0)
		}
		u, _ := pgMeanSD(ds)
		return u, gain
	}
	loops, wins := diff("Role", 0)
	refreshed, _ := diff("Refresh", 0)
	bpc, _ := diff("Plain", 3)
	accuracy, _ := diff("Plain", 4)
	verdict := "not_met"
	if len(seeds) < 3 {
		verdict = "partial"
	} else if positive && loops <= -10 && wins >= 2 && refreshed <= 5 && bpc <= .02 && accuracy >= -.5 && all4 >= -5 {
		verdict = "supported"
	}
	b.line("together", "%d,%d,%.8f,%.8f,%.8f,%.8f,%.8f,%s", len(seeds), wins, loops, refreshed, bpc, accuracy, all4, verdict)
	return b
}

func crCheckTables(t *testing.T, b pgTables) {
	t.Helper()
	for key, lines := range b {
		raw := lines.String()
		if strings.Contains(raw, "%!") {
			t.Fatal("formatting error", key)
		}
		records, err := csv.NewReader(strings.NewReader(raw)).ReadAll()
		if err != nil || len(records) == 0 {
			t.Fatal("missing table or inconsistent columns", key, err)
		}
	}
}

func TestContextReuseSummary(t *testing.T) {
	key := os.Getenv("REUSE_SUMMARY")
	if key == "" {
		t.Skip("REUSE_SUMMARY=all or archive")
	}
	t.Chdir("../..")
	seeds := pgSeeds
	path, uldir := crRoot, ulRoot
	if key == "archive" {
		path = crArchive + "runs/"
		uldir = path
	} else if key != "all" {
		seeds = ulSeed(key)
	}
	b := crSummary(t, path, uldir, seeds)
	crCheckTables(t, b)
	if key == "archive" {
		for k, w := range b {
			a, e := os.ReadFile(crArchive + k + ".csv")
			mustWiki(e)
			if string(a) != w.String() {
				t.Fatal("archive mismatch", k)
			}
		}
	} else {
		b.save(crRoot + "tables/")
	}
	fmt.Print(b["decision"].String(), b["together"].String())
}
func TestContextReuseScoring(t *testing.T) {
	good := crAnswerFor("健太", "健司", "健太。", 1, 5)
	extra := crAnswerFor("健", "司", "健太。", 1, 5)
	other := crAnswerFor("健太", "健司", "健司。", 5, 1)
	if !good.Exact || !good.Name || extra.Exact || !extra.Name || other.Exact || other.Name || !other.Listed || !other.First {
		t.Fatal("exact answer vs prefix")
	}
	var c crCount
	c.add([4]crAnswer{good, good, good, good})
	c.add([4]crAnswer{good, other, good, other})
	if c.n != 2 || c.all != 1 || c.exact != 6 || c.choice != 6 || c.alwaysFirst != 1 || c.allChoices != 1 {
		t.Fatal(c)
	}
	b := pgTables{}
	crGroups(t, b, crEval{Model: "fixture", Split: "test", Results: make([][4]crAnswer, 384)})
	crCheckTables(t, b)
	if len(strings.Split(strings.SplitN(b["answers"].String(), "\n", 2)[0], ",")) != 15+len(crMeasures) {
		t.Fatal("answer column count")
	}
}
