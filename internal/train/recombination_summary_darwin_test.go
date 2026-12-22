//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

var cxAnswers = []string{"all4_pct", "exact_pct", "name_pct", "listed_pct", "first_pct", "pos1_pct", "pos2_pct", "prob1", "prob2", "copy1", "copy2", "copy_stop"}
var cxProse = []string{"bpc", "accuracy_pct", "event_pct", "dup4_pct", "distinct", "teacher_copy", "free_copy"}

type cxCounts struct {
	n, exact, name, listed, first, complete int
	position                                [2]int
	focus                                   [2]float64
	copy                                    [3]float64
}

func cxAll(row [4]cxResult, a int) bool {
	for _, v := range row {
		if v.Exact&(1<<a) == 0 {
			return false
		}
	}
	return true
}
func (c *cxCounts) add(row [4]cxResult, a int) {
	c.n++
	c.complete += qBool(cxAll(row, a))
	for _, v := range row {
		c.exact += v.Exact >> a & 1
		c.name += v.Name >> a & 1
		c.listed += v.Listed >> a & 1
		c.first += v.First >> a & 1
		for k := range 2 {
			c.position[k] += v.Position[k]
			c.focus[k] += v.Focus[k]
		}
		if a == 1 {
			for k := range 3 {
				c.copy[k] += v.Borrow[k]
			}
		}
	}
}
func (c cxCounts) rates() []float64 {
	q := c.n * 4
	n := float64(q)
	return []float64{pgPct(c.complete, c.n), pgPct(c.exact, q), pgPct(c.name, q), pgPct(c.listed, q), pgPct(c.first, q), pgPct(c.position[0], q), pgPct(c.position[1], q), c.focus[0] / n, c.focus[1] / n, c.copy[0] / n, c.copy[1] / n, c.copy[2] / n}
}

func cxScenes(b pgTables, key string, rows [][4]cxResult, groups []crGroup, a int) map[string][]float64 {
	stats := map[string][]float64{}
	for base := 0; base < len(groups); base += 96 {
		kind := groups[base].Kind
		for _, topic := range []string{"all", "所有", "移動", "時間", "因果"} {
			r := cxCounts{}
			good, bad := -1, -1
			for j := base; j < base+96; j++ {
				if groups[j].Kind != kind {
					panic("test block")
				}
				if topic != "all" && groups[j].Topic != topic {
					continue
				}
				if cxAll(rows[j], a) {
					if good < 0 {
						good = j
					}
				} else if bad < 0 {
					bad = j
				}
				r.add(rows[j], a)
			}
			if topic == "all" && r.n != 96 || topic != "all" && r.n != 24 {
				panic("test size")
			}
			v := r.rates()
			b.line("answers", "%s,%s,%s,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%s", key, kind, topic, r.n, 4*r.n, r.complete, r.exact, r.name, r.listed, r.first, r.position[0], r.position[1], good, bad, ulFloats(v))
			if topic == "all" {
				stats[kind] = v
			}
		}
	}
	return stats
}

func cxOrdinary(b pgTables, key string, rows [][2]cxText, a int) []float64 {
	var both []float64
	for j, src := range []string{"Wiki", "Book", "both"} {
		n, hits, events, dup, distinct := 0, 0, 0, 0, 0
		bits, c, g := 0., 0., 0.
		for i, row := range rows {
			if j != 2 && i/128 != j {
				continue
			}
			z := row[a]
			n++
			hits += z.Correct
			events += z.Event
			dup += z.Dup4
			distinct += z.Distinct
			bits += z.Bits
			c += z.Borrow
			g += z.FreeBorrow
		}
		v := []float64{bits / float64(n*64), pgPct(hits, n*64), pgPct(events, n), pgPct(dup, n*45), float64(distinct) / float64(n), c / float64(n*64), g / float64(n*48)}
		b.line("natural", "%s,%s,%d,%d,%d,%d,%d,%d,%s", key, src, n, hits, n*64, events, dup, n*45, ulFloats(v))
		if j == 2 {
			both = v
		}
	}
	return both
}

func cxOK(x, y []float64) bool { return x[0]-y[0] <= .02 && x[1]-y[1] >= -.5 && x[2]-y[2] <= 5 }
func cxGoal(qa []float64) bool { return qa[0] >= 80 && qa[1] >= 90 }

func cxSummarize(t *testing.T, path, apdir string, seeds []int, pointOnly bool) pgTables {
	b := pgTables{}
	b.line("answers", "model,kind,topic,scenes,questions,all4,exact,name,listed,first,pos1,pos2,first_all4,first_failure,%s", strings.Join(cxAnswers, ","))
	b.line("natural", "model,source,windows,hits,labels,events,duplicates4,windows4,%s", strings.Join(cxProse, ","))
	b.line("fit", "model,training_kind,count,active,mean_gate,loss_before,loss_after")
	b.line("training", "model,step,prose_bpc,answer_bpc,answer_correct,answer_chars,position_correct,name_chars,penalties,seconds")
	b.line("overview", "arm,kind,metric,trials,mean,sd")
	b.line("paired", "seed,arm,vs,kind,both,only_arm,only_reference,neither,first_improved,first_worse")
	b.line("contrasts", "arm,vs,kind,metric,trials,mean,sd,up,down")
	b.line("decision", "arm,vs,kind,trials,all4_pp,sd,up,down,verdict")
	b.line("targets", "arm,kind,seeds,exact_pct,all4_pct,meets_both,vs_point_bpc,accuracy_pp,events_pp,prose_retained")
	stats := map[string]map[string][]float64{}
	groups := cxGroups()
	labels := []string{"natural"}
	for j := 0; j < len(groups); j += 96 {
		labels = append(labels, groups[j].Kind)
	}
	arms, sources := cxArms, cxSources
	match := [][2]string{{"Copy", "Point"}, {"Both", "Copy"}, {"Both", "Cross"}, {"Cross", "Point"}, {"Both", "Point"}}
	if pointOnly {
		arms, sources, match = arms[:2], sources[:1], match[:1]
	}
	for _, seed := range seeds {
		point := apLoadRun(t, apdir, pgName("Point", seed))
		views := map[string]struct {
			ix   int
			rows [][4]cxResult
		}{}
		var normal string
		for _, src := range sources {
			name := pgName(src, seed)
			r := cxLoadEval(t, path, src, seed)
			p := point
			if src == "Cross" {
				p = cxLoadRun(t, path, name)
				cxPairRuns(t, point, p)
			}
			if p.Weight != r.Weight {
				t.Fatal("source", name)
			}
			for _, v := range p.Blocks {
				b.line("training", "%s,%d,%.8f,%.8f,%d,%d,%d,%d,%d,%.5f", name, v.Stop, v.Clean.bpc(), v.Answer.bpc(), v.Answer.Hits, v.Answer.N, v.Look.Correct, v.Look.Count, v.Negative.Penalties, v.TrainSeconds+v.MineSeconds)
			}
			fit := cxFitRead(t, path, src, seed)
			if src == "Point" {
				normal = fit.Order
			} else if normal != fit.Order {
				t.Fatal("gate examples")
			}
			for k, title := range []string{"prose", "name", "stop"} {
				b.line("fit", "%s,%s,%d,%d,%.8f,%.8f,%.8f", fit.Name, title, fit.Counts[k], fit.Positive[k], fit.Mean[k], fit.Before, fit.After)
			}
			for a, arm := range []string{src, cxWith(src)} {
				key := pgName(arm, seed)
				views[arm] = struct {
					ix   int
					rows [][4]cxResult
				}{a, r.Answer}
				stats[key] = cxScenes(b, key, r.Answer, groups, a)
				stats[key]["natural"] = cxOrdinary(b, key, r.Prose, a)
			}
		}
		for _, pair := range match {
			x, y := views[pair[0]], views[pair[1]]
			for j := 0; j < len(groups); j += 96 {
				both, up, down, neither, firstUp, firstDown := 0, 0, 0, 0, -1, -1
				for i := j; i < j+96; i++ {
					a, z := cxAll(x.rows[i], x.ix), cxAll(y.rows[i], y.ix)
					switch {
					case a && z:
						both++
					case a:
						up++
						if firstUp < 0 {
							firstUp = i
						}
					case z:
						down++
						if firstDown < 0 {
							firstDown = i
						}
					default:
						neither++
					}
				}
				b.line("paired", "%d,%s,%s,%s,%d,%d,%d,%d,%d,%d", seed, pair[0], pair[1], groups[j].Kind, both, up, down, neither, firstUp, firstDown)
			}
		}
	}

	means := map[string]map[string][]float64{}
	for _, arm := range arms {
		means[arm] = map[string][]float64{}
	}
	for _, label := range labels {
		metrics := cxAnswers
		if label == "natural" {
			metrics = cxProse
		}
		for i, metric := range metrics {
			for _, arm := range arms {
				var v []float64
				for _, s := range seeds {
					row := stats[pgName(arm, s)][label]
					if len(row) != len(metrics) {
						t.Fatal("metric count")
					}
					v = append(v, row[i])
				}
				mean, sd := pgMeanSD(v)
				means[arm][label] = append(means[arm][label], mean)
				b.line("overview", "%s,%s,%s,%d,%.8f,%.8f", arm, label, metric, len(seeds), mean, sd)
			}
			for _, pair := range match {
				up, down := 0, 0
				var diffs []float64
				for _, s := range seeds {
					v := stats[pgName(pair[0], s)][label][i] - stats[pgName(pair[1], s)][label][i]
					up += qBool(v > 0)
					down += qBool(v < 0)
					diffs = append(diffs, v)
				}
				avg, sd := pgMeanSD(diffs)
				b.line("contrasts", "%s,%s,%s,%s,%d,%.8f,%.8f,%d,%d", pair[0], pair[1], label, metric, len(seeds), avg, sd, up, down)
				if metric == "all4_pct" && (pair[0] == "Copy" && pair[1] == "Point" && label == "U00" || pair[0] == "Both" && pair[1] == "Copy" && label == "U11") {
					verdict := "exploratory"
					if len(seeds) == 3 {
						verdict = apDirection(avg, up, down)
					}
					b.line("decision", "%s,%s,%s,%d,%.8f,%.8f,%d,%d,%s", pair[0], pair[1], label, len(seeds), avg, sd, up, down, verdict)
				}
			}
		}
	}
	base := means["Point"]["natural"]
	for _, arm := range arms {
		z := means[arm]["natural"]
		for _, label := range labels[1:] {
			x := means[arm][label]
			b.line("targets", "%s,%s,%d,%.8f,%.8f,%t,%.8f,%.8f,%.8f,%t", arm, label, len(seeds), x[1], x[0], cxGoal(x), z[0]-base[0], z[1]-base[1], z[2]-base[2], cxOK(z, base))
		}
	}
	crCheckTables(t, b)
	return b
}
func TestRecombinationSummary(t *testing.T) {
	key := os.Getenv("CX_SUMMARY")
	if key == "" {
		t.Skip("CX_SUMMARY=all, point, seed, or archive")
	}
	t.Chdir("../..")
	path, apdir, seeds := cxRoot, apRoot, pgSeeds
	pointOnly := strings.HasPrefix(key, "point")
	if key == "archive" {
		path = cxArchive + "runs/"
		apdir = path
	} else if key != "all" && key != "point" {
		seeds = ulSeed(strings.TrimPrefix(key, "point-"))
	}
	b := cxSummarize(t, path, apdir, seeds, pointOnly)
	if key == "archive" {
		for k, w := range b {
			x, e := os.ReadFile(cxArchive + k + ".csv")
			mustWiki(e)
			if string(x) != w.String() {
				t.Fatal("archive", k)
			}
		}
	} else if pointOnly {
		b.save(cxRoot + "preview/")
	} else {
		b.save(cxRoot + "tables/")
	}
	fmt.Print(b["decision"].String())
}
func TestRecombinationCounts(t *testing.T) {
	x := [4]cxResult{{Exact: 3, Name: 3}, {Exact: 2, Name: 3}, {Exact: 3, Name: 3}, {Exact: 3, Name: 3}}
	a, b := cxCounts{}, cxCounts{}
	a.add(x, 0)
	b.add(x, 1)
	if a.exact != 3 || b.exact != 4 || a.complete != 0 || b.complete != 1 || a.rates()[1] != 75 || b.rates()[2] != 100 {
		t.Fatal(a, b)
	}
	good := []float64{80, 90}
	if !cxGoal(good) || cxGoal([]float64{79, 99}) || cxGoal([]float64{99, 89}) {
		t.Fatal("thresholds")
	}
	if !cxOK([]float64{.02, -.5, 5}, []float64{0, 0, 0}) || cxOK([]float64{0, 0, 5.01}, []float64{0, 0, 0}) {
		t.Fatal("prose limits")
	}
}
