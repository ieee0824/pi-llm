//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"math/bits"
	"os"
	"slices"
	"strings"
	"testing"
)

type gdStats struct{ groups, complete, correct, first, pos1, pos2 int }

func (d *gdStats) add(x gdCounts, a int) {
	d.groups++
	d.complete += qBool(x.Exact[a] == 15)
	d.correct += bits.OnesCount8(x.Exact[a])
	d.first += bits.OnesCount8(x.First[a])
	d.pos1 += bits.OnesCount8(x.Position[0])
	d.pos2 += bits.OnesCount8(x.Position[1])
}
func (d gdStats) rates() []float64 {
	n := 4 * d.groups
	return []float64{pgPct(d.complete, d.groups), pgPct(d.correct, n), pgPct(d.first, n), pgPct(d.pos1, n), pgPct(d.pos2, n)}
}

var gdMetrics = []string{"all4_pct", "exact_pct", "first_pct", "position1_pct", "position2_pct"}

func gdBuckets(s gdSet) []string {
	n := s.Gap.N
	file := s.Style + "@"
	fields := []string{file + fmt.Sprint(n)}
	if s.Style != "22" && (n == 14 || n == 15) {
		fields = append(fields, file+"14-15")
	}
	if n >= 19 {
		fields = append(fields, file+"19-20")
	}
	return fields
}

type gdCell struct {
	card int
	mask uint8
}
type gdPanel struct {
	cases  map[string][]gdCell
	scores map[string][]float64
}

func gdPanelFor(b pgTables, name string, a int, sets []gdSet, v gdReport) gdPanel {
	res := gdPanel{map[string][]gdCell{}, map[string][]float64{}}
	agg := map[string]*gdStats{}
	for j, s := range sets {
		for _, topic := range []string{"all", "所有", "移動", "時間", "因果"} {
			var z gdStats
			changes, up, down := 0, 0, 0
			for k, h := range s.Rows {
				if topic != "all" && h.Topic != topic {
					continue
				}
				x := v.Groups[j][k]
				z.add(x, a)
				if topic == "all" {
					for _, label := range gdBuckets(s) {
						if agg[label] == nil {
							agg[label] = new(gdStats)
						}
						agg[label].add(x, a)
						res.cases[label] = append(res.cases[label], gdCell{j*gdSize + k, x.Exact[a]})
					}
				}
				if s.Gap.N == 15 {
					prev := v.Groups[j-1][k]
					changes += bits.OnesCount8(x.Changed[a])
					up += qBool(x.Exact[a] == 15 && prev.Exact[a] != 15)
					down += qBool(x.Exact[a] != 15 && prev.Exact[a] == 15)
				}
			}
			b.line("by_gap", "%s,%s,%s,%d,%s,%d,%d,%d,%d,%d,%d,%d,%s", name, s.Style, s.Gap.Family, s.Gap.N, topic, z.groups, 4*z.groups, z.complete, z.correct, z.first, z.pos1, z.pos2, ulFloats(z.rates()))
			if s.Gap.N == 15 {
				b.line("one_char", "%s,%s,%s,%s,%d,%d,%d,%d,%d,%.8f", name, s.Style, s.Gap.Family, topic, z.groups, 4*z.groups, up, down, changes, pgPct(changes, 4*z.groups))
			}
		}
	}
	for _, tag := range gdSorted(agg) {
		d := agg[tag]
		vals := d.rates()
		b.line("scores", "%s,%s,%d,%d,%d,%d,%d,%d,%d,%s,%t", name, tag, d.groups, 4*d.groups, d.complete, d.correct, d.first, d.pos1, d.pos2, ulFloats(vals), cxGoal(vals))
		res.scores[tag] = vals
	}
	// U00 and U11 differ in the two clause templates but describe the
	// same event. Require both sets of four questions, not either one.
	if len(sets) == 16 {
		for _, span := range []string{"14-15", "16"} {
			x, y := res.cases["00@"+span], res.cases["11@"+span]
			d := gdStats{}
			tag := "00+11@" + span
			for i, row := range x {
				if y[i].card-row.card != 8*gdSize {
					panic("alignment")
				}
				mask := row.mask & y[i].mask
				d.groups++
				d.complete += qBool(mask == 15)
				res.cases[tag] = append(res.cases[tag], gdCell{row.card, mask})
			}
			b.line("both_forms", "%s,%s,%d,%d,%.8f", name, span, d.groups, d.complete, pgPct(d.complete, d.groups))
			res.scores[tag] = []float64{pgPct(d.complete, d.groups)}
		}
	}
	if len(v.Text) > 0 {
		res.scores["natural"] = cxOrdinary(b, name, v.Text, a)
	}
	return res
}
func gdSorted[T any](m map[string]T) []string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
func gdPair(b pgTables, seed int, arm, vs string, left, right gdPanel) {
	for _, tag := range gdSorted(left.cases) {
		xs, ys := left.cases[tag], right.cases[tag]
		if len(xs) != len(ys) {
			panic("unequal rows")
		}
		var n [4]int
		up, down := -1, -1
		for i, x := range xs {
			y := ys[i]
			if x.card != y.card {
				panic("unpaired")
			}
			k := qBool(x.mask == 15)*2 + qBool(y.mask == 15)
			n[k]++
			if k == 2 && up < 0 {
				up = x.card
			}
			if k == 1 && down < 0 {
				down = x.card
			}
		}
		b.line("paired", "%d,%s,%s,%s,%d,%d,%d,%d,%d,%d", seed, arm, vs, tag, n[3], n[2], n[1], n[0], up, down)
	}
}
func gdDecision(delta []float64) string {
	if len(delta) != 3 {
		return "pending"
	}
	mean, _ := pgMeanSD(delta)
	up, down := 0, 0
	for _, x := range delta {
		up += qBool(x > 0)
		down += qBool(x < 0)
	}
	if mean >= 10 && up >= 2 {
		return "support"
	}
	if mean <= -10 && down >= 2 {
		return "against"
	}
	return "unclear"
}
func gdSummarize(t *testing.T, root, refDir string, seeds []int, pilot bool, arms []string) pgTables {
	b := pgTables{}
	b.line("by_gap", "model,style,family,length,topic,groups,questions,all4,exact,first,pos1,pos2,%s", strings.Join(gdMetrics, ","))
	b.line("one_char", "model,style,family,topic,groups,questions,gained,lost,changes,changed_pct")
	b.line("scores", "model,range,groups,questions,all4,exact,first,pos1,pos2,%s,goal", strings.Join(gdMetrics, ","))
	b.line("both_forms", "model,range,groups,all8,all8_pct")
	b.line("natural", "model,source,count,hits,labels,events,duplicates4,windows4,%s", strings.Join(cxProse, ","))
	b.line("fit", "model,kind,count,active,mean_gate,before,after")
	b.line("training", "model,step,prose_bpc,answer_bpc,answer_correct,answer_chars,position_correct,name_chars,penalties,seconds")
	b.line("paired", "seed,arm,vs,range,both,only_arm,only_reference,neither,first_improved,first_worse")
	b.line("overview", "arm,range,metric,trials,mean,sd")
	b.line("contrasts", "arm,vs,range,metric,trials,mean,sd,up,down")
	b.line("decision", "arm,vs,range,trials,mean,sd,verdict")
	b.line("guard", "arm,vs,trials,bpc,accuracy_pp,cycles_pp,basic_16_pp,prose_held,basic_16_held")
	sets := gdSets(pilot)
	if pilot {
		arms = []string{"Point"}
	}
	var pairs [][2]string
	for _, arm := range arms {
		pairs = append(pairs, [2]string{gdLabel(arm, 1), arm})
	}
	if len(arms) == 3 {
		for i := range 2 {
			x, y, z := gdLabel("Wide", i), gdLabel("Narrow", i), gdLabel("Cross", i)
			pairs = append(pairs, [2]string{x, y}, [2]string{x, z}, [2]string{y, z})
		}
	}
	type matrix map[string][][]float64
	data := map[string]matrix{}
	for _, seed := range seeds {
		var ref apProgress
		if !pilot {
			ref = cxLoadRun(t, refDir, pgName("Cross", seed))
		}
		panels := map[string]gdPanel{}
		var order string
		for _, arm := range arms {
			path := root
			if arm == "Point" || arm == "Cross" {
				path = refDir
			}
			f := gdFitRecord(t, path, arm, seed)
			v := gdRead(t, root, arm, seed, sets)
			if order == "" {
				order = f.Order
			}
			if f.Order != order || v.Weight != f.Weight || v.Gate != f.Gate {
				t.Fatal("gate", v.Name)
			}
			for j, label := range []string{"natural", "name", "period"} {
				b.line("fit", "%s,%s,%d,%d,%.8f,%.8f,%.8f", f.Name, label, f.Counts[j], f.Positive[j], f.Mean[j], f.Before, f.After)
			}
			if !pilot {
				run := ref
				if arm != "Cross" {
					run = gdLoadRun(t, root, arm, ref)
				}
				if run.Weight != v.Weight {
					t.Fatal("model mismatch", arm)
				}
				for _, x := range run.Blocks {
					b.line("training", "%s,%d,%.8f,%.8f,%d,%d,%d,%d,%d,%.4f", run.Name, x.Stop, x.Clean.bpc(), x.Answer.bpc(), x.Answer.Hits, x.Answer.N, x.Look.Correct, x.Look.Count, x.Negative.Penalties, x.TrainSeconds+x.MineSeconds)
				}
			}
			for a := range 2 {
				label := gdLabel(arm, a)
				p := gdPanelFor(b, pgName(label, seed), a, sets, v)
				panels[label] = p
				if data[label] == nil {
					data[label] = matrix{}
				}
				for leg, z := range p.scores {
					data[label][leg] = append(data[label][leg], z)
				}
			}
		}
		for _, pair := range pairs {
			gdPair(b, seed, pair[0], pair[1], panels[pair[0]], panels[pair[1]])
		}
	}
	n := len(seeds)
	metric := func(s string, i int) string {
		if s == "natural" {
			return cxProse[i]
		}
		if strings.HasPrefix(s, "00+11") {
			return "all8_pct"
		}
		return gdMetrics[i]
	}
	for _, key := range gdSorted(data) {
		for _, leg := range gdSorted(data[key]) {
			for i := range data[key][leg][0] {
				var a []float64
				for _, v := range data[key][leg] {
					a = append(a, v[i])
				}
				mean, sd := pgMeanSD(a)
				b.line("overview", "%s,%s,%s,%d,%.8f,%.8f", key, leg, metric(leg, i), n, mean, sd)
			}
		}
	}
	for _, p := range pairs {
		l, r := data[p[0]], data[p[1]]
		avg := map[string][]float64{}
		for _, leg := range gdSorted(l) {
			for j := range l[leg][0] {
				var diff []float64
				up, down := 0, 0
				for k, a := range l[leg] {
					d := a[j] - r[leg][k][j]
					diff = append(diff, d)
					up += qBool(d > 0)
					down += qBool(d < 0)
				}
				m, s := pgMeanSD(diff)
				avg[leg] = append(avg[leg], m)
				b.line("contrasts", "%s,%s,%s,%s,%d,%.8f,%.8f,%d,%d", p[0], p[1], leg, metric(leg, j), n, m, s, up, down)
				if j == 0 && (leg == "00@14-15" || leg == "11@14-15") && p[0] == "WideCopy" && p[1] == "NarrowCopy" {
					b.line("decision", "%s,%s,%s,%d,%.8f,%.8f,%s", p[0], p[1], leg, n, m, s, gdDecision(diff))
				}
			}
		}
		if !pilot {
			prose := avg["natural"]
			x := avg["00@16"][0]
			b.line("guard", "%s,%s,%d,%.8f,%.8f,%.8f,%.8f,%t,%t", p[0], p[1], n, prose[0], prose[1], prose[2], x, cxOK(prose, make([]float64, 3)), x >= -10)
		}
	}
	return b
}
func TestGapLengthSummary(t *testing.T) {
	key := os.Getenv("GD_SUMMARY")
	if key == "" {
		t.Skip("GD_SUMMARY=all")
	}
	t.Chdir("../..")
	seeds, root, refDir := pgSeeds, gdRoot, cxRoot
	if key == "archive" {
		root = gdArchive + "runs/"
		refDir = root
	} else if key != "all" {
		seeds = ulSeed(key)
	}
	arms := gdArms
	if v := os.Getenv("GD_ARMS"); v != "" {
		if key == "archive" {
			t.Fatal("all arms required")
		}
		arms = strings.Split(v, ",")
		if len(arms) > len(gdArms) || !slices.Equal(arms, gdArms[:len(arms)]) {
			t.Fatal("arms")
		}
	}
	for _, pilot := range []bool{true, false} {
		if !pilot && os.Getenv("GD_ONLY_PROBE") == "1" && key != "archive" {
			continue
		}
		b := gdSummarize(t, root, refDir, seeds, pilot, arms)
		prefix := "tables/"
		if pilot {
			prefix = "probe/"
		}
		if key == "archive" {
			for k, v := range b {
				u, e := os.ReadFile(gdArchive + prefix + k + ".csv")
				mustWiki(e)
				if string(u) != v.String() {
					t.Fatal("archive", k)
				}
			}
		} else {
			b.save(gdRoot + prefix)
		}
		if !pilot {
			fmt.Print(b["decision"].String())
		}
	}
}
func TestGapLengthRules(t *testing.T) {
	if gdDecision([]float64{30, 0, 0}) != "unclear" || gdDecision([]float64{20, 10, 0}) != "support" || gdDecision([]float64{-20, -11, 1}) != "against" || gdDecision([]float64{80}) != "pending" {
		t.Fatal("change threshold")
	}
	x := [4]cxResult{{Exact: 3, First: 3}, {Exact: 1, First: 3}, {Exact: 2, First: 2}, {Exact: 2, First: 2}}
	y := gdMasks(x, [4][2]string{}, [4][2]string{}, true)
	if y.Exact != [2]uint8{3, 13} || y.First != [2]uint8{3, 15} || y.Changed != [2]uint8{} {
		t.Fatal("mask", y)
	}
	s := gdStats{}
	s.add(y, 1)
	if s.complete != 0 || s.correct != 3 || s.first != 4 {
		t.Fatal(s)
	}
}
