//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func apDirection(diff float64, up, down int) string {
	if diff >= 10 && up >= 2 {
		return "support"
	}
	if diff <= -10 && down >= 2 {
		return "against"
	}
	return "undecided"
}
func apOK(v, a []float64) bool { return v[3]-a[3] <= .05 && v[4]-a[4] >= -1 && v[0]-a[0] <= 10 }

func apAll(g [4]crAnswer) bool {
	for _, x := range g {
		if !x.Exact {
			return false
		}
	}
	return true
}

var apLabels = []string{"main", "A", "B", "C", "D", "E", "F", "所有", "移動", "時間", "因果"}

func apCohort(label string, h crGroup) bool {
	return label == h.Kind || h.Kind < "E" && (label == "main" || label == h.Topic)
}

func apFocus(b pgTables, v apTest) map[string][]float64 {
	out := map[string][]float64{}
	groups := crMaterial("reserve")
	for _, label := range apLabels {
		var f [2]apHead
		for i, h := range groups {
			if !apCohort(label, h) {
				continue
			}
			for _, row := range v.Focus[i] {
				for j, z := range row {
					f[j].add(z)
				}
			}
		}
		for j, z := range f {
			if z.Count == 0 {
				continue
			}
			vals := []float64{pgPct(z.Correct, z.Count), z.Probability / float64(z.Count), z.Loss / float64(z.Count)}
			b.line("focus", "%s,%s,%d,%d,%d,%s", v.Model, label, j+1, z.Count, z.Correct, ulFloats(vals))
			out[label] = append(out[label], vals...)
		}
	}
	return out
}

func apDiff(b pgTables, seed int, x, y apTest, label string) {
	same, up, down, neither, firstUp, firstDown := 0, 0, 0, 0, -1, -1
	for i, h := range crMaterial("reserve") {
		if !apCohort(label, h) {
			continue
		}
		u, v := apAll(x.Results[i]), apAll(y.Results[i])
		switch {
		case u && v:
			same++
		case u:
			up++
			if firstUp < 0 {
				firstUp = i
			}
		case v:
			down++
			if firstDown < 0 {
				firstDown = i
			}
		default:
			neither++
		}
	}
	b.line("paired", "%d,%s,%d,%d,%d,%d,%d,%d", seed, label, same, up, down, neither, firstUp, firstDown)
}

func apSummary(t *testing.T, root, uldir, crdir string, seeds []int) pgTables {
	b := pgTables{}
	b.line("answers", "model,cohort,groups,questions,all4,exact,name_prefix,listed_prefix,first_char,two_choice,ties,all4_names,all4_choices,pick_x,pick_y,%s", strings.Join(crMeasures, ","))
	b.line("scores", "model,doc,n,duplicates4,windows4,events,tails,hits,labels,reused_chars,%s", strings.Join(rsMeasures, ","))
	b.line("focus", "model,cohort,letter,count,top1_correct,top1_pct,mean_probability,mean_nats")
	b.line("paired", "seed,cohort,both,point_only,write_only,neither,first_point_only,first_write_only")
	b.line("training", "model,step,ce_bpc,answer_bpc,answer_correct,answer_chars,top1_correct,chars,top1_pct,mean_probability,penalties,seconds")
	b.line("overview", "arm,cohort,metric,trials,mean,sd")
	b.line("decision", "cohort,seeds,point_minus_write_all4_pp,sd,up,down,direction")
	b.line("combined", "arm,all4_pct,bpc_minus_fixed,accuracy_pp_minus_fixed,events_pp_minus_fixed,within_limits,stable_and_within_limits")
	b.line("contrasts", "cohort,metric,seeds,point_minus_write,sd,up,down")
	answers := map[string]map[string][]float64{}
	focus := map[string]map[string][]float64{}
	natural := map[string][]float64{}
	var reference rsResult
	for _, seed := range seeds {
		a, z := apLoadRun(t, root, pgName("Point", seed)), apLoadRun(t, root, pgName("Write", seed))
		apPaired(t, a, z)
		fixed, joint := ulLoadRun(t, uldir, pgName("Fixed", seed)), crReadRun(t, crdir, pgName("Joint", seed))
		if a.Original != fixed.Original || a.Original != joint.Original {
			t.Fatal("original")
		}
		byName := map[string]string{"Fixed": fixed.Weight, "Joint": joint.Weight, "Write": z.Weight, "Point": a.Weight}
		for _, p := range []apProgress{z, a} {
			for _, r := range p.Blocks {
				b.line("training", "%s,%d,%.8f,%.8f,%d,%d,%d,%d,%.8f,%.8f,%d,%.3f", p.Name, r.Stop, r.Clean.bpc(), r.Answer.bpc(), r.Answer.Hits, r.Answer.N, r.Look.Correct, r.Look.Count, pgPct(r.Look.Correct, r.Look.Count), r.Look.Probability/float64(r.Look.Count), r.Negative.Penalties, r.TrainSeconds+r.MineSeconds)
			}
		}
		var pair [2]apTest
		for _, arm := range apArms {
			name := pgName(arm, seed)
			qa := apAnswers(t, root, name)
			v := mpReadScores(t, root, name, "natural", apManifest)
			if qa.Weight != byName[arm] || qa.Weight != v.Weight {
				t.Fatal("wrong weight", name)
			}
			answers[name] = crGroups(t, b, qa.crEval)
			focus[name] = apFocus(b, qa)
			if reference.Name == "" {
				reference = v.rsResult
			}
			natural[name] = rsTabulate(t, b, v.rsResult, reference)
			if arm == "Point" {
				pair[0] = qa
			}
			if arm == "Write" {
				pair[1] = qa
			}
		}
		for _, l := range apLabels {
			apDiff(b, seed, pair[0], pair[1], l)
		}
	}
	labels := append([]string{"natural"}, apLabels...)
	means := map[string]map[string][]float64{}
	for _, arm := range apArms {
		means[arm] = map[string][]float64{}
	}
	for _, label := range labels {
		metrics := rsMeasures
		values := func(n string) []float64 { return natural[n] }
		if label != "natural" {
			metrics = append([]string{}, crMeasures...)
			for j := 1; j <= 2; j++ {
				if j == 2 && label == "A" {
					break
				}
				for _, k := range []string{"top1_pct", "probability", "nats"} {
					metrics = append(metrics, fmt.Sprintf("letter%d_%s", j, k))
				}
			}
			values = func(n string) []float64 { return append(append([]float64{}, answers[n][label]...), focus[n][label]...) }
		}
		for i, metric := range metrics {
			for _, arm := range apArms {
				var samples []float64
				for _, seed := range seeds {
					x := values(pgName(arm, seed))
					if len(x) != len(metrics) {
						t.Fatal("columns", arm, label)
					}
					samples = append(samples, x[i])
				}
				mean, sd := pgMeanSD(samples)
				means[arm][label] = append(means[arm][label], mean)
				b.line("overview", "%s,%s,%s,%d,%.8f,%.8f", arm, label, metric, len(seeds), mean, sd)
			}
			var diffs []float64
			up, down := 0, 0
			for _, seed := range seeds {
				d := values(pgName("Point", seed))[i] - values(pgName("Write", seed))[i]
				diffs = append(diffs, d)
				up += qBool(d > 0)
				down += qBool(d < 0)
			}
			mean, sd := pgMeanSD(diffs)
			b.line("contrasts", "%s,%s,%d,%.8f,%.8f,%d,%d", label, metric, len(seeds), mean, sd, up, down)
			if metric == "all4_pct" && (label == "main" || label == "E" || label == "F") {
				result := "exploratory"
				if label != "F" && len(seeds) == 3 {
					result = apDirection(mean, up, down)
				}
				b.line("decision", "%s,%d,%.8f,%.8f,%d,%d,%s", label, len(seeds), mean, sd, up, down, result)
			}
		}
	}
	fix := means["Fixed"]["natural"]
	for _, arm := range apArms {
		x := means[arm]["natural"]
		rate := means[arm]["main"][0]
		ok := apOK(x, fix)
		b.line("combined", "%s,%.8f,%.8f,%.8f,%.8f,%t,%t", arm, rate, x[3]-fix[3], x[4]-fix[4], x[0]-fix[0], ok, len(seeds) == 3 && ok && rate >= 50)
	}
	crCheckTables(t, b)
	return b
}
func TestAnswerPositionSummary(t *testing.T) {
	key := os.Getenv("POINT_SUMMARY")
	if key == "" {
		t.Skip("POINT_SUMMARY=all or archive")
	}
	t.Chdir("../..")
	seeds := pgSeeds
	path, uldir, crdir := apRoot, ulRoot, crRoot
	if key == "archive" {
		path = apArchive + "runs/"
		uldir = path
		crdir = path
	} else if key != "all" {
		seeds = ulSeed(key)
	}
	b := apSummary(t, path, uldir, crdir, seeds)
	if key == "archive" {
		for k, w := range b {
			a, e := os.ReadFile(apArchive + k + ".csv")
			mustWiki(e)
			if string(a) != w.String() {
				t.Fatal("archive mismatch", k)
			}
		}
	} else {
		b.save(apRoot + "tables/")
	}
	fmt.Print(b["decision"].String(), b["combined"].String())
}
func TestAnswerPositionRules(t *testing.T) {
	if apDirection(10, 2, 1) != "support" || apDirection(-10, 1, 2) != "against" || apDirection(9.9999, 3, 0) != "undecided" || apDirection(12, 1, 2) != "undecided" {
		t.Fatal("decision")
	}
	if !apOK([]float64{10, 0, 0, .05, 0}, []float64{0, 0, 0, 0, 1}) || apOK([]float64{10.001, 0, 0, 0, 0}, []float64{0, 0, 0, 0, 1}) {
		t.Fatal("limits")
	}
}
