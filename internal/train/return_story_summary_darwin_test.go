//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

var stStoryMetrics = []string{"all4_pct", "exact_pct", "actor_pct", "target_pct", "object_pct", "sentence1_pct", "second_actor_pct", "cycles_pct", "length"}
var stNormalMetrics = []string{"bpc", "accuracy_pct", "any_pct", "last_pct", "dup4_pct", "last_dup4_pct", "leak_pct", "forced_loop_pct"}

func stAll(row [4]stCompletion) bool {
	for _, v := range row {
		if v.Prefix != 6 {
			return false
		}
	}
	return true
}

func stReportStories(b pgTables, kind string, z stEval, lo int) []float64 {
	var rates []float64
	for _, part := range []string{"all", "lend", "borrow", "on_time", "late"} {
		entire, n, chars, cycles, good, bad := 0, 0, 0, 0, -1, -1
		var ok [6]int
		for j := lo; j < lo+192; j++ {
			row := z.Cases[j]
			if stAll(row) {
				entire++
				if good < 0 {
					good = j
				}
			} else if bad < 0 {
				bad = j
			}
			for k, m := range row {
				if part == "lend" && j%8 >= 4 || part == "borrow" && j%8 < 4 || part == "on_time" && k%2 != 0 || part == "late" && k%2 == 0 {
					continue
				}
				n++
				chars += m.Runes
				cycles += qBool(m.Period > 0)
				for p := 0; p < m.Prefix; p++ {
					ok[p]++
				}
			}
		}
		if part == "all" {
			rates = []float64{pgPct(entire, 192), pgPct(ok[5], n), pgPct(ok[0], n), pgPct(ok[1], n), pgPct(ok[2], n), pgPct(ok[3], n), pgPct(ok[4], n), pgPct(cycles, n), float64(chars) / float64(n)}
			b.line("stories", "%s,%s,192,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%s", z.Name, kind, n, entire, ok[0], ok[1], ok[2], ok[3], ok[4], ok[5], cycles, good, bad, ulFloats(rates))
		} else {
			if n != 384 {
				panic("counterfactual slice")
			}
			b.line("forms", "%s,%s,%s,%d,%d,%d,%d,%d,%d,%d,%.8f", z.Name, kind, part, n, ok[0], ok[1], ok[2], ok[3], ok[4], ok[5], pgPct(ok[5], n))
		}
	}
	return rates
}

func stReportText(b pgTables, z stEval) []float64 {
	var rates []float64
	for j, part := range []string{"Wiki", "Book", "both"} {
		n, bits, hits, any, last, dup, tail, leak, loop := 0, 0., 0, 0, 0, 0, 0, 0, 0
		for i, x := range z.Ordinary {
			if j != 2 && i/128 != j {
				continue
			}
			n++
			bits += x.Bits
			hits += x.Hits
			any += x.AllEvent
			last += x.TailEvent
			dup += x.AllDup4
			tail += x.TailDup4
			leak += qBool(x.Leak)
			loop += qBool(x.OpeningLoop)
		}
		v := []float64{bits / float64(n*64), pgPct(hits, n*64), pgPct(any, n), pgPct(last, n), pgPct(dup, n*125), pgPct(tail, n*45), pgPct(leak, n), pgPct(loop, n)}
		b.line("natural", "%s,%s,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%s", z.Name, part, n, hits, n*64, any, last, dup, n*125, tail, n*45, leak, loop, ulFloats(v))
		if j == 2 {
			rates = v
		}
	}
	return rates
}

func stHeld(v, u []float64) bool {
	return v[0]-u[0] <= .02 && v[1]-u[1] >= -.5 && v[2]-u[2] <= 5 && v[6]-u[6] <= 5
}
func stProseDecision(avg float64, up, down int) string {
	switch {
	case avg <= -5 && down >= 2:
		return "support"
	case avg >= 5 && up >= 2:
		return "against"
	default:
		return "undecided"
	}
}

func stSummarize(t *testing.T, path, newdir string, seeds []int) pgTables {
	b := pgTables{}
	b.line("training", "model,step,text_bpc,story_hits,story_labels,position_correct,pointer_chars,penalties,training_seconds,mining_seconds")
	b.line("fit", "model,group,count,active,mean_gate,loss_before,loss_after")
	b.line("stories", "model,kind,scenes,trials,all4,actor,target,object,sentence1,second_actor,exact,cycles,first_all,first_missed,%s", strings.Join(stStoryMetrics, ","))
	b.line("forms", "model,kind,form,questions,actor,target,object,sentence1,second_actor,exact,exact_pct")
	b.line("natural", "model,source,windows,hits,letters,cycles,last_cycles,duplicates,windows4,last_duplicates,last_windows4,leak,forced_loop,%s", strings.Join(stNormalMetrics, ","))
	b.line("siblings", "model,example,older_probability,younger_probability,so_probability")
	b.line("paired", "kind,seed,arm,vs,both,only_arm,only_reference,neither,first_improved,first_worse")
	b.line("overview", "arm,kind,metric,trials,mean,sd")
	b.line("contrasts", "arm,vs,kind,metric,trials,mean,sd,up,down")
	b.line("decision", "arm,vs,kind,metric,trials,mean,sd,up,down,verdict")
	b.line("targets", "arm,kind,trials,exact_pct,all4_pct,meets_goal")
	b.line("prose_check", "arm,vs,trials,bpc,accuracy_pp,cycles_pp,leak_pp,retained")
	stats := map[string]map[string][]float64{}
	qaDiff := [][2]string{{"Locate", "Script"}, {"Relay", "Locate"}, {"Relay", "Script"}}
	for _, s := range seeds {
		orig := mpLoadRun(t, newdir, pgName("New", s))
		f := stFitRead(t, path, s)
		for j, label := range []string{"ordinary", "pointer", "rest"} {
			b.line("fit", "%s,%s,%d,%d,%.8f,%.8f,%.8f", f.Name, label, f.Counts[j], f.Positive[j], f.Mean[j], f.Before, f.After)
		}
		weights := map[string]string{"New": orig.Weight}
		var ctrl stRun
		for _, a := range stTrainArms {
			z := stReadRun(t, path, a, s)
			if z.Original != orig.Weight || z.OriginState != orig.Checks[len(orig.Checks)-1].State {
				t.Fatal("base", z.Name)
			}
			weights[a] = z.Weight
			if a == "Calm" {
				ctrl = z
			} else {
				stMatch(t, ctrl, z)
			}
			for _, v := range z.Blocks {
				b.line("training", "%s,%d,%.8f,%d,%d,%d,%d,%d,%.5f,%.5f", z.Name, v.Stop, v.Clean.bpc(), v.Answer.Hits, v.Answer.N, v.Look.Correct, v.Look.Count, v.Negative.Penalties, v.TrainSeconds, v.MineSeconds)
			}
		}
		weights["Relay"] = weights["Locate"]
		runs := map[string]stEval{}
		for _, a := range stTextArms {
			z := stLoadEval(t, path, a, s)
			if z.Weight != weights[a] {
				t.Fatal("weights", a)
			}
			runs[a] = z
			for i, x := range z.Ordinary {
				if x.PromptHash != runs["New"].Ordinary[i].PromptHash {
					t.Fatal("different input", z.Name, i)
				}
			}
			stats[z.Name] = map[string][]float64{"natural": stReportText(b, z)}
			if len(z.Cases) > 0 {
				for j, h := range stKinds {
					stats[z.Name][h] = stReportStories(b, h, z, j*192)
				}
			}
			for _, x := range z.Sisters {
				b.line("siblings", "%s,%d,%.10f,%.10f,%.10f", z.Name, x.Item, x.Sister, x.Younger, x.So)
			}
		}
		for _, pair := range qaDiff {
			for j, h := range stKinds {
				both, up, down, neither, firstUp, firstDown := 0, 0, 0, 0, -1, -1
				for i := j * 192; i < (j+1)*192; i++ {
					x, y := stAll(runs[pair[0]].Cases[i]), stAll(runs[pair[1]].Cases[i])
					switch {
					case x && y:
						both++
					case x:
						up++
						if firstUp < 0 {
							firstUp = i
						}
					case y:
						down++
						if firstDown < 0 {
							firstDown = i
						}
					default:
						neither++
					}
				}
				b.line("paired", "%s,%d,%s,%s,%d,%d,%d,%d,%d,%d", h, s, pair[0], pair[1], both, up, down, neither, firstUp, firstDown)
			}
		}
	}

	means := map[string]map[string][]float64{}
	for _, a := range stTextArms {
		means[a] = map[string][]float64{}
	}
	for _, kind := range append([]string{"natural"}, stKinds...) {
		metric, arms, match := stStoryMetrics, stAnswerArms, qaDiff
		if kind == "natural" {
			metric, arms = stNormalMetrics, stTextArms
			match = append(slices.Clone(qaDiff), [2]string{"Calm", "New"})
			for _, a := range stAnswerArms {
				for _, base := range []string{"Calm", "New"} {
					match = append(match, [2]string{a, base})
				}
			}
		}
		for j, m := range metric {
			for _, arm := range arms {
				var series []float64
				for _, s := range seeds {
					series = append(series, stats[pgName(arm, s)][kind][j])
				}
				mean, sd := pgMeanSD(series)
				means[arm][kind] = append(means[arm][kind], mean)
				b.line("overview", "%s,%s,%s,%d,%.8f,%.8f", arm, kind, m, len(seeds), mean, sd)
			}
			for _, pair := range match {
				var v []float64
				up, down := 0, 0
				for _, s := range seeds {
					d := stats[pgName(pair[0], s)][kind][j] - stats[pgName(pair[1], s)][kind][j]
					v = append(v, d)
					up += qBool(d > 0)
					down += qBool(d < 0)
				}
				mean, sd := pgMeanSD(v)
				b.line("contrasts", "%s,%s,%s,%s,%d,%.8f,%.8f,%d,%d", pair[0], pair[1], kind, m, len(seeds), mean, sd, up, down)
				primary := kind == "U" && m == "all4_pct" && (pair == qaDiff[0] || pair == qaDiff[1])
				prose := kind == "natural" && m == "dup4_pct" && pair == [2]string{"Calm", "New"}
				if primary || prose {
					verdict := "exploratory"
					if len(seeds) == 3 {
						if primary {
							verdict = apDirection(mean, up, down)
						} else {
							verdict = stProseDecision(mean, up, down)
						}
					}
					b.line("decision", "%s,%s,%s,%s,%d,%.8f,%.8f,%d,%d,%s", pair[0], pair[1], kind, m, len(seeds), mean, sd, up, down, verdict)
				}
			}
		}
	}
	for _, arm := range stTextArms {
		v := means[arm]["natural"]
		for _, base := range []string{"New", "Calm"} {
			if base == arm {
				continue
			}
			ref := means[base]["natural"]
			b.line("prose_check", "%s,%s,%d,%.8f,%.8f,%.8f,%.8f,%t", arm, base, len(seeds), v[0]-ref[0], v[1]-ref[1], v[2]-ref[2], v[6]-ref[6], stHeld(v, ref))
		}
		if slices.Contains(stAnswerArms, arm) {
			for _, kind := range stKinds {
				a := means[arm][kind]
				b.line("targets", "%s,%s,%d,%.8f,%.8f,%t", arm, kind, len(seeds), a[1], a[0], cxGoal(a))
			}
		}
	}
	crCheckTables(t, b)
	return b
}

func TestReturnStorySummary(t *testing.T) {
	key := os.Getenv("ST_SUMMARY")
	if key == "" {
		t.Skip("ST_SUMMARY=all, a seed, or archive")
	}
	t.Chdir("../..")
	path, old, seeds := stRoot, mpRoot, pgSeeds
	if key == "archive" {
		path = stArchive + "runs/"
		old = path
	} else if key != "all" {
		seeds = ulSeed(key)
	}
	b := stSummarize(t, path, old, seeds)
	if key == "archive" {
		for k, w := range b {
			data, e := os.ReadFile(stArchive + k + ".csv")
			mustWiki(e)
			if string(data) != w.String() {
				t.Fatal("archive", k)
			}
		}
	} else {
		b.save(stRoot + "tables/")
	}
	fmt.Print(b["decision"].String())
}

func TestReturnStoryRules(t *testing.T) {
	if stProseDecision(-5, 1, 2) != "support" || stProseDecision(5, 2, 1) != "against" || stProseDecision(-7, 2, 1) != "undecided" {
		t.Fatal("effect")
	}
	ref := make([]float64, 8)
	x := []float64{.02, -.5, 5, 0, 0, 0, 5, 0}
	if !stHeld(x, ref) {
		t.Fatal("limits")
	}
	x[6] += .0001
	if stHeld(x, ref) {
		t.Fatal("leak")
	}
	// Check all numerator/denominator paths with one incomplete story.
	b := pgTables{}
	z := stEval{Name: "toy", Cases: make([][4]stCompletion, 192), Ordinary: make([]stSample, 256)}
	for i := range z.Cases {
		for k := range 4 {
			z.Cases[i][k] = stCompletion{Prefix: 6, Runes: 25, Stops: 2}
		}
	}
	z.Cases[7][3].Prefix = 5
	z.Ordinary[22] = stSample{Bits: 64, Hits: 1, AllEvent: 1, AllDup4: 1, Leak: true}
	a, p := stReportStories(b, "toy", z, 0), stReportText(b, z)
	if a[0] != pgPct(191, 192) || a[1] != pgPct(767, 768) || a[6] != 100 || p[0] != 1./256 || p[1] != pgPct(1, 16384) || p[4] != pgPct(1, 32000) || p[6] != pgPct(1, 256) {
		t.Fatal("counts", a, p)
	}
	crCheckTables(t, b)
}
