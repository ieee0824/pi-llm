//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

type rsCount struct {
	ulRates
	two, eight, distinct, trained int
}

func (z *rsCount) add(x ulCase, aux rsText) {
	if x.Dup4 != aux.Dup4 || qBool(x.Event.Period > 0) != aux.Event || aux.Trained3 < 0 || aux.Trained3 > 46 || aux.Distinct < 1 || aux.Distinct > 48 || aux.Dup4 < 0 || aux.Dup4 > 44 || aux.Dup8 < 0 || aux.Dup8 > 40 || aux.Dup2 < 0 || aux.Dup2 > 46 {
		panic("auxiliary values")
	}
	z.ulRates.add(x)
	z.two += aux.Dup2
	z.eight += aux.Dup8
	z.distinct += aux.Distinct
	z.trained += aux.Trained3
}
func (z rsCount) results() []float64 {
	return append(z.row(), pgPct(z.two, z.count*47), pgPct(z.eight, z.count*41), float64(z.distinct)/float64(z.count), pgPct(z.trained, z.count*46))
}

var rsMeasures = append(slices.Clone(ulMeasures), "dup2_pct", "dup8_pct", "mean_distinct", "seen3_pct")

func rsTabulate(t *testing.T, b pgTables, v, base rsResult) []float64 {
	if v.Trigrams != base.Trigrams || !slices.Equal(v.Truth, base.Truth) {
		t.Fatal("reference", v.Name)
	}
	var model, truth [3]rsCount
	for i, x := range v.Cases {
		if x.Window != base.Cases[i].Window || len(x.Output) != 64 || x.Source != i/128 || x.Index != i%128 || x.Full.N != 64 || x.Far.N != 24 || x.Shuffled.N != 24 || x.Reused.N != base.Cases[i].Reused.N {
			t.Fatal("not paired")
		}
		for _, at := range []int{i / 128, 2} {
			model[at].add(x, v.Output[i])
			u := v.Truth[i]
			truth[at].add(ulCase{Dup4: u.Dup4, Event: onPoint{Period: u.Event}}, u)
		}
	}
	for i, doc := range []string{"Wiki", "Book", "both"} {
		z := model[i]
		b.line("scores", "%s,%s,%d,%d,%d,%d,%d,%d,%d,%d,%s", v.Name, doc, z.count, z.dup4, z.count*45, z.any, z.tail, z.natural.Hits, z.natural.N, z.echo.N, ulFloats(z.results()))
		if v.Name == pgName("Base", 42) {
			q := truth[i]
			b.line("reference", "%s,%d,%d,%d,%d,%.8f,%.8f,%.8f,%.8f,%.8f,%.8f", doc, q.count, q.dup4, q.count*45, q.any, pgPct(q.dup4, q.count*45), pgPct(q.any, q.count), pgPct(q.two, q.count*47), pgPct(q.eight, q.count*41), float64(q.distinct)/float64(q.count), pgPct(q.trained, q.count*46))
		}
	}
	return model[2].results()
}
func rsDecision(d4, loops, bpc, acc float64, low, high int) string {
	if d4 >= 5 && high >= 2 {
		return "worse"
	}
	if d4 <= -5 && low >= 2 {
		if loops > 5 || bpc > .02 || acc < -.5 {
			return "cost_too_high"
		}
		return "supported"
	}
	return "inconclusive"
}
func rsContrast(t *testing.T, b pgTables, rows map[string][]float64, data map[string]rsResult, seeds []int, a, z string) {
	var d [][]float64
	low, high := 0, 0
	for _, s := range seeds {
		x, y := pgName(a, s), pgName(z, s)
		delta := slices.Clone(rows[x])
		for j, f := range rows[y] {
			delta[j] -= f
		}
		low += qBool(delta[2] < 0)
		high += qBool(delta[2] > 0)
		d = append(d, delta)
		up, down, added, resolved, net := 0, 0, 0, 0, 0
		var diff [256]int
		for i, v := range data[x].Output {
			old := data[y].Output[i]
			dx := v.Dup4 - old.Dup4
			up += qBool(dx > 0)
			down += qBool(dx < 0)
			added += qBool(v.Event > old.Event)
			resolved += qBool(v.Event < old.Event)
			diff[i] = dx
			net += dx
		}
		if math.Abs(pgPct(net, 11520)-delta[2]) > 1e-7 || pgPct(added-resolved, 256) != delta[0] {
			t.Fatal("counts")
		}
		b.line("paired", "%s,%s,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%s", a, z, s, net, down, up, resolved, added, slices.Index(diff[:], slices.Min(diff[:])), slices.Min(diff[:]), slices.Index(diff[:], slices.Max(diff[:])), slices.Max(diff[:]), ulFloats(delta))
	}
	if len(seeds) != 3 {
		return
	}
	mean := make([]float64, len(rsMeasures))
	for i, name := range rsMeasures {
		x, sd := pgMeanSD([]float64{d[0][i], d[1][i], d[2][i]})
		mean[i] = x
		b.line("changes", "%s,%s,%s,%.8f,%.8f", a, z, name, x, sd)
	}
	b.line("decisions", "%s,%s,%d,%d,%.8f,%.8f,%.8f,%.8f,%s", a, z, low, high, mean[2], mean[0], mean[3], mean[4], rsDecision(mean[2], mean[0], mean[3], mean[4], low, high))
}

func rsEffects(b pgTables, rows map[string][]float64, seeds []int) {
	for k, what := range []string{"span", "replay", "interaction"} {
		var x []float64
		lower, higher := 0, 0
		for _, s := range seeds {
			value := func(arm string) float64 { return rows[pgName(arm, s)][2] }
			a, z, q, r := value("Span"), value("Refresh"), value("SpanReplay"), value("Replay")
			v := [3]float64{((a - z) + (q - r)) * .5, ((r - z) + (q - a)) * .5, (q - r) - (a - z)}[k]
			lower += qBool(v < 0)
			higher += qBool(v > 0)
			x = append(x, v)
			b.line("factors", "%s,%d,%.8f", what, s, v)
		}
		mean, sd := pgMeanSD(x)
		verdict := "inconclusive"
		switch {
		case len(x) < 3:
			verdict = "partial"
		case k == 2:
			verdict = "descriptive"
		case mean <= -3 && lower >= 2:
			verdict = "lower"
		case mean >= 3 && higher >= 2:
			verdict = "higher"
		}
		b.line("effects", "%s,%.8f,%.8f,%d,%d,%s", what, mean, sd, lower, higher, verdict)
	}
}
func TestRepSpanSummary(t *testing.T) {
	key := os.Getenv("SPAN_SUMMARY")
	if key == "" {
		t.Skip("SPAN_SUMMARY=all or archive")
	}
	t.Chdir("../..")
	path, uldir := rsRoot, ulRoot
	seeds := pgSeeds
	if key == "archive" {
		path = rsArchive + "runs/"
		uldir = path
	} else if key != "all" {
		seeds = ulSeed(key)
	}
	b := pgTables{}
	b.line("scores", "model,doc,n,duplicates4,windows4,events,tails,hits,labels,reused_chars,%s", strings.Join(rsMeasures, ","))
	b.line("reference", "doc,n,duplicates4,windows4,events,dup4_pct,any_pct,dup2_pct,dup8_pct,mean_distinct,seen3_pct")
	b.line("training", "model,step,chars,bpc,fresh_wiki,fresh_book,from_first,from_second,from_third,from_fourth,penalties,ul_nats,negative_schedule_sha256,state_sha256")
	b.line("overview", "model,metric,mean,sd")
	b.line("paired", "arm,vs,seed,net_dup4,lower_outputs,higher_outputs,resolved,induced,best_row,best_change,worst_row,worst_change,%s", strings.Join(rsMeasures, ","))
	b.line("changes", "arm,vs,metric,mean,sd")
	b.line("decisions", "arm,vs,seeds_lower,seeds_higher,dup4_pp,any_pp,delta_bpc,accuracy_pp,verdict")
	b.line("factors", "factor,seed,dup4_pp")
	b.line("effects", "factor,mean_pp,sd_pp,seeds_lower,seeds_higher,verdict")
	data := map[string]rsResult{}
	rows := map[string][]float64{}
	arms := append(slices.Clone(ulArms), rsNew...)
	for _, s := range seeds {
		var prior []ulRun
		var span rsRun
		for _, arm := range arms {
			name := pgName(arm, s)
			v := rsRead(t, path, name)
			data[name] = v
			base := data[pgName("Base", s)]
			rows[name] = rsTabulate(t, b, v, base)
			if arm == "Base" {
				continue
			}
			if slices.Contains(ulArms, arm) {
				r := ulLoadRun(t, uldir, name)
				if v.Weight != r.Weight || base.Weight != r.Original {
					t.Fatal("wrong model", name)
				}
				prior = append(prior, r)
				continue
			}
			r := rsLoadRun(t, path, name)
			if r.Weight != v.Weight || r.Original != base.Weight || r.Order != prior[0].Order || r.Prompts != prior[0].Prompts || r.Seed != s {
				t.Fatal("weights or order", name)
			}
			switch arm {
			case "Replay":
				rsVerifyStart(t, r.Blocks[0], prior[2].Blocks[0])
			case "Span":
				span = r
			case "SpanReplay":
				rsVerifyStart(t, r.Blocks[0], span.Blocks[0])
				if r.Schedule[0] != span.Schedule[0] {
					t.Fatal("initial schedule")
				}
			}
			for j, z := range r.Blocks {
				c := r.Counts[j]
				b.line("training", "%s,%d,%d,%.8f,%d,%d,%d,%d,%d,%d,%d,%.8f,%s,%s", name, z.Stop, z.Clean.N, z.Clean.bpc(), z.Negative.Candidates[0], z.Negative.Candidates[1], c[0], c[1], c[2], c[3], z.Negative.Penalties, z.NegativeNats, r.Schedule[j], z.State)
			}
		}
		ulPaired(t, prior)
	}
	for j, arm := range arms {
		for _, ref := range arms[:j] {
			rsContrast(t, b, rows, data, seeds, arm, ref)
		}
		for i, name := range rsMeasures {
			var a []float64
			for _, s := range seeds {
				a = append(a, rows[pgName(arm, s)][i])
			}
			mean, sd := pgMeanSD(a)
			b.line("overview", "%s,%s,%.8f,%.8f", arm, name, mean, sd)
		}
	}
	rsEffects(b, rows, seeds)
	if key == "archive" {
		for name, v := range b {
			x, e := os.ReadFile(rsArchive + name + ".csv")
			mustWiki(e)
			if string(x) != v.String() {
				t.Fatal("archive mismatch", name)
			}
		}
	} else {
		b.save(rsRoot + "tables/")
	}
	fmt.Print(b["effects"].String(), b["decisions"].String())
}
func TestRepSpanDecision(t *testing.T) {
	if rsDecision(-5, 5, .02, -.5, 2, 1) != "supported" || rsDecision(-6, 5, .021, 0, 3, 0) != "cost_too_high" || rsDecision(-5, 5.1, 0, 0, 3, 0) != "cost_too_high" || rsDecision(-5, 0, 0, 0, 1, 2) != "inconclusive" || rsDecision(5, 0, 0, 0, 1, 2) != "worse" {
		t.Fatal("thresholds")
	}
}
