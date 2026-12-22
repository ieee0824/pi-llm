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

type ulRates struct {
	count, any, tail, dup4      int
	natural, echo, far, swapped pgRate
}

func ulAccumulate(a *pgRate, b pgRate) {
	if b.N < b.Hits || b.N < 0 || b.Hits < 0 || !finite(b.Bits) || b.Bits < 0 {
		panic("score")
	}
	a.N += b.N
	a.Hits += b.Hits
	a.Bits += b.Bits
}
func (r *ulRates) add(v ulCase) {
	r.count++
	r.any += qBool(v.Event.Period > 0)
	r.tail += qBool(v.Tail > 0)
	r.dup4 += v.Dup4
	ulAccumulate(&r.natural, v.Full)
	ulAccumulate(&r.echo, v.Reused)
	ulAccumulate(&r.far, v.Far)
	ulAccumulate(&r.swapped, v.Shuffled)
}
func (r ulRates) row() []float64 {
	return []float64{pgPct(r.any, r.count), pgPct(r.tail, r.count), pgPct(r.dup4, 45*r.count), r.natural.bpc(), pgPct(r.natural.Hits, r.natural.N), r.echo.bpc(), pgPct(r.echo.Hits, r.echo.N), r.swapped.bpc() - r.far.bpc()}
}

var ulMeasures = []string{"any_pct", "tail_pct", "dup4_pct", "bpc", "accuracy_pct", "reused_bpc", "reused_accuracy_pct", "swap_cost_bpc"}

func ulFloats(xs []float64) string {
	out := make([]string, len(xs))
	for j, v := range xs {
		if !finite(v) {
			panic("invalid metric")
		}
		out[j] = fmt.Sprintf("%.8f", v)
	}
	return strings.Join(out, ",")
}

func ulTabulate(t *testing.T, b pgTables, v ulEvaluation, ref ulEvaluation, all map[string][]float64) {
	var per [3]ulRates
	patterns := map[string]int{}
	for i, u := range v.Cases {
		r := ref.Cases[i]
		if u.Source != i/128 || u.Index != i%128 || len(u.Window) != 64 || len(u.Output) != 64 || u.Window != r.Window || u.Reused.N != r.Reused.N || u.Full.N != 64 || u.Shuffled.N != 24 || u.Far.N != 24 || u.Tail < 0 || u.Tail > 16 || u.Dup4 < 0 || u.Dup4 > 44 {
			t.Fatal("measurement", v.Name, i)
		}
		p := u.Event
		if p.Period == 0 {
			if p != (onPoint{}) || u.Tail != 0 || u.Loop != "" {
				t.Fatal("missing event")
			}
		} else {
			if p.Period > 16 || p.Start < 1 || p.Repeat != p.Start+p.Period || p.Finish != p.Start+max(6, 3*p.Period)-1 || p.Finish+p.Extra > 48 || len(u.Loop) != 64 {
				t.Fatal("wrong event", p)
			}
			patterns[u.Loop]++
		}
		per[u.Source].add(u)
		per[2].add(u)
	}
	common := 0
	for _, n := range patterns {
		common = max(common, n)
	}
	for j, d := range []string{"Wiki", "Book", "both"} {
		r := per[j]
		if r.count != 128 && r.count != 256 {
			t.Fatal("count")
		}
		b.line("scores", "%s,%s,%d,%d,%d,%d,%d,%d,%d,%d,%s", v.Name, d, r.count, r.any, r.tail, r.natural.Hits, r.natural.N, r.echo.Hits, r.echo.N, r.far.N, ulFloats(r.row()))
	}
	b.line("cycles", "%s,%d,%d,%d", v.Name, per[2].any, len(patterns), common)
	all[v.Name] = per[2].row()
	expected := ulPairs()
	for _, task := range []string{"所有", "移動", "時間", "因果", "all", "貸借"} {
		n, hits, both, gain, top := 0, 0, 0, 0, 0
		margin, pso := 0., 0.
		for j, a := range v.Pairs {
			if !finite(a.Margin[0]+a.Margin[1]) || a.Key != expected[j].Key || a.Task != expected[j].Task {
				t.Fatal("contrast")
			}
			if a.Task != task && (task != "all" || a.Task == "貸借") {
				continue
			}
			n++
			both += qBool(a.Margin[0] > 0 && a.Margin[1] > 0)
			gain += qBool(a.Margin[0]+a.Margin[1] > 0)
			for k := range 2 {
				hits += qBool(a.Margin[k] > 0)
				margin += a.Margin[k]
				pso += a.PSo[k]
				top += qBool(a.TopSo[k])
			}
		}
		if task == "貸借" {
			if n != 32 {
				t.Fatal("neutral count")
			}
			b.line("loans", "%s,%d,%d,%.8f,%d,%.8f", v.Name, n, gain, margin/float64(2*n), top, pso*100/float64(2*n))
		} else {
			b.line("roles", "%s,%s,%d,%d,%d,%d,%.8f,%.8f", v.Name, task, n, hits, both, gain, pgPct(hits, 2*n), margin/float64(2*n))
		}
	}
}

func ulVerdict(loop, bpc, acc, threshold float64, better, worse int) string {
	if loop >= threshold && worse >= 2 {
		return "more_loops"
	}
	if loop <= -threshold && better >= 2 {
		if bpc > .02 || acc < -.5 {
			return "cost_too_high"
		}
		return "supported"
	}
	return "inconclusive"
}

func ulCompare(t *testing.T, b pgTables, rows map[string][]float64, runs map[string]ulEvaluation, seeds []int, arm, against string) {
	var diff [][]float64
	improved, worse := 0, 0
	for _, s := range seeds {
		x, y := pgName(arm, s), pgName(against, s)
		d := slices.Clone(rows[x])
		for i := range d {
			d[i] -= rows[y][i]
		}
		diff = append(diff, d)
		improved += qBool(d[0] < 0)
		worse += qBool(d[0] > 0)
		resolved, newly, changed, still := 0, 0, 0, 0
		left, right := runs[x].Cases, runs[y].Cases
		for i, v := range left {
			if v.Window != right[i].Window {
				t.Fatal("pairing")
			}
			present, was := v.Loop != "", right[i].Loop != ""
			resolved += qBool(!present && was)
			newly += qBool(present && !was)
			changed += qBool(present && was && v.Loop != right[i].Loop)
			still += qBool(present && was)
		}
		if math.Abs(pgPct(newly-resolved, 256)-d[0]) > 1e-6 {
			t.Fatal("changes")
		}
		b.line("paired", "%s,%s,%d,%d,%d,%d,%d,%s", arm, against, s, resolved, newly, still, changed, ulFloats(d))
	}
	if len(seeds) != 3 {
		return
	}
	mean := make([]float64, len(ulMeasures))
	for i, q := range ulMeasures {
		v, sd := pgMeanSD([]float64{diff[0][i], diff[1][i], diff[2][i]})
		b.line("changes", "%s,%s,%s,%.8f,%.8f", arm, against, q, v, sd)
		mean[i] = v
	}
	threshold := 10.
	if against == "Fixed" {
		threshold = 5
	}
	b.line("verdict", "%s,%s,%d,%d,%.8f,%.8f,%.8f,%s", arm, against, improved, worse, mean[0], mean[3], mean[4], ulVerdict(mean[0], mean[3], mean[4], threshold, improved, worse))
}

func TestRepLearnSummary(t *testing.T) {
	key := os.Getenv("LEARN_SUMMARY")
	if key == "" {
		t.Skip("LEARN_SUMMARY=all or archive")
	}
	t.Chdir("../..")
	seeds := pgSeeds
	root := ulRoot
	if key == "archive" {
		root = ulArchive + "runs/"
	} else if key != "all" {
		seeds = ulSeed(key)
	}
	b := pgTables{}
	rows := map[string][]float64{}
	values := map[string]ulEvaluation{}
	header := strings.Join(ulMeasures, ",")
	b.line("scores", "model,source,n,any,terminal,hits,labels,reused_hits,reused_labels,swap_labels,%s", header)
	b.line("cycles", "model,first_events,distinct_cycles,most_frequent_count")
	b.line("roles", "model,task,pairs,correct_first,both_right,positive_interaction,accuracy_pct,margin_bits")
	b.line("loans", "model,pairs,positive_borrower_interaction,borrower_margin_bits,so_top,so_probability_pct")
	b.line("checks", "model,origin_sha256,model_sha256,order_sha256,prompt_sha256")
	b.line("training", "model,step,teacher_chars,train_bpc,wiki_found,book_found,unique,negative_labels,ul_nats_sum,generate_s,train_s,state_sha256")
	b.line("paired", "model,vs,seed,resolved,induced,both,different_cycles,%s", header)
	b.line("changes", "model,vs,metric,mean,sd")
	b.line("verdict", "model,vs,seeds_lower,seeds_higher,delta_any_pp,delta_bpc,delta_accuracy_pp,verdict")
	b.line("overview", "model,metric,mean,sd")
	for _, seed := range seeds {
		var logs []ulRun
		for _, arm := range ulArms {
			name := pgName(arm, seed)
			v := ulParse(t, root, name+"-test")
			values[name] = v
			base := values[pgName("Base", seed)]
			ulTabulate(t, b, v, base, rows)
			if arm == "Base" {
				continue
			}
			r := ulLoadRun(t, root, name)
			logs = append(logs, r)
			if r.Original != base.Weight || r.Weight != v.Weight {
				t.Fatal("evaluated wrong model")
			}
			b.line("checks", "%s,%s,%s,%s,%s", name, r.Original, r.Weight, r.Order, r.Prompts)
			for _, a := range r.Blocks {
				b.line("training", "%s,%d,%d,%.8f,%d,%d,%d,%d,%.8f,%.3f,%.3f,%s", name, a.Stop, a.Clean.N, a.Clean.bpc(), a.Negative.Candidates[0], a.Negative.Candidates[1], a.Negative.Unique, a.Negative.Penalties, a.NegativeNats, a.MineSeconds, a.TrainSeconds, a.State)
			}
		}
		ulPaired(t, logs)
	}
	for j, arm := range ulArms {
		for _, other := range ulArms[:j] {
			ulCompare(t, b, rows, values, seeds, arm, other)
		}
		for k, metric := range ulMeasures {
			var series []float64
			for _, s := range seeds {
				series = append(series, rows[pgName(arm, s)][k])
			}
			avg, sd := pgMeanSD(series)
			b.line("overview", "%s,%s,%.8f,%.8f", arm, metric, avg, sd)
		}
	}
	if key == "archive" {
		for name, buf := range b {
			data, e := os.ReadFile(ulArchive + name + ".csv")
			mustWiki(e)
			if string(data) != buf.String() {
				t.Fatal("archive mismatch", name)
			}
		}
	} else {
		b.save(ulRoot + "tables/")
	}
	if len(seeds) == 3 {
		fmt.Print(b["verdict"].String())
	} else {
		fmt.Print(b["scores"].String())
	}
}

func TestRepLearnThreshold(t *testing.T) {
	for _, a := range []struct {
		r, b, p   float64
		win, lose int
		want      string
	}{
		{-10, .02, -.5, 2, 1, "supported"}, {-12, .0201, -.1, 2, 0, "cost_too_high"}, {-10, 0, -.6, 3, 0, "cost_too_high"},
		{-11, .01, 0, 1, 1, "inconclusive"}, {10, .01, 0, 0, 2, "more_loops"}, {-9.9, 0, 0, 3, 0, "inconclusive"},
	} {
		if got := ulVerdict(a.r, a.b, a.p, 10, a.win, a.lose); got != a.want {
			t.Fatal(got, a)
		}
	}
}
