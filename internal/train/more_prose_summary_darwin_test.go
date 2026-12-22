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

func mpVerdict(a, d, z, p, goal float64, better, worse, loops int) (string, bool) {
	bpc := "inconclusive"
	if z <= -goal && better >= 2 && p >= -.5 {
		bpc = "supported"
	} else if z >= goal && worse >= 2 && p <= .5 {
		bpc = "opposite"
	}
	return bpc, a <= -10 && d <= -5 && loops >= 2
}
func TestMoreProseVerdict(t *testing.T) {
	for _, v := range []struct {
		a, d, z, p float64
		b, w, l    int
		verdict    string
		gen        bool
	}{
		{-10, -5, -.02, -.5, 2, 1, 2, "supported", true}, {-10, -5, -.019, 0, 3, 0, 1, "inconclusive", false},
		{-10, -4.99, -.03, -.51, 3, 0, 3, "inconclusive", false}, {-12, -5, .02, .5, 1, 2, 2, "opposite", true},
		{-9, -6, .02, .51, 0, 3, 3, "inconclusive", false},
	} {
		x, g := mpVerdict(v.a, v.d, v.z, v.p, .02, v.b, v.w, v.l)
		if x != v.verdict || g != v.gen {
			t.Fatal(v, x, g)
		}
	}
}
func mpContrast(t *testing.T, b pgTables, rows map[string][]float64, data map[string]mpEvalData, seeds []int, arm, ref string) {
	var ds [][]float64
	improve, worse, loops := 0, 0, 0
	for _, s := range seeds {
		key, origin := pgName(arm, s), pgName(ref, s)
		x, y := data[key], data[origin]
		diff := slices.Clone(rows[key])
		for j := range diff {
			diff[j] -= rows[origin][j]
		}
		ds = append(ds, diff)
		improve += qBool(diff[3] < 0)
		worse += qBool(diff[3] > 0)
		loops += qBool(diff[0] < 0)
		ok, reg, up, down, solved, newFail := 0, 0, 0, 0, -1, -1
		for i, v := range x.Cases {
			old := y.Cases[i]
			if v.Window != old.Window {
				t.Fatal("pairing")
			}
			if old.Loop != "" && v.Loop == "" {
				ok++
				if solved < 0 {
					solved = i
				}
			}
			if old.Loop == "" && v.Loop != "" {
				reg++
				if newFail < 0 {
					newFail = i
				}
			}
			up += qBool(v.Full.Bits < old.Full.Bits)
			down += qBool(v.Full.Bits > old.Full.Bits)
		}
		if math.Abs(pgPct(reg-ok, 256)-diff[0]) > 1e-7 {
			t.Fatal("loop pairing")
		}
		b.line("paired", "%s,%s,%d,%d,%d,%d,%d,%d,%d,%s", arm, ref, s, up, down, ok, reg, solved, newFail, ulFloats(diff))
	}
	if len(seeds) != 3 {
		return
	}
	var means []float64
	for j, name := range rsMeasures {
		a, sd := pgMeanSD([]float64{ds[0][j], ds[1][j], ds[2][j]})
		means = append(means, a)
		b.line("changes", "%s,%s,%s,%.8f,%.8f", arm, ref, name, a, sd)
	}
	cutoff := .05
	if ref == "Again" {
		cutoff = .02
	}
	pred, gen := mpVerdict(means[0], means[2], means[3], means[4], cutoff, improve, worse, loops)
	b.line("decisions", "%s,%s,%d,%d,%d,%.8f,%.8f,%.8f,%.8f,%s,%t", arm, ref, improve, worse, loops, means[3], means[4], means[0], means[2], pred, gen)
}

func mpSummary(t *testing.T, path, part string, seeds []int) pgTables {
	b := pgTables{}
	b.line("scores", "model,doc,n,duplicates4,windows4,events,tails,hits,labels,reused_chars,%s", strings.Join(rsMeasures, ","))
	b.line("reference", "doc,n,duplicates4,windows4,events,dup4_pct,any_pct,dup2_pct,dup8_pct,mean_distinct,seen3_pct")
	b.line("years", "model,doc,n,generated,gold,both,generated_only")
	b.line("overview", "arm,doc,metric,mean,sd")
	b.line("paired", "arm,vs,seed,lower_bpc,higher_bpc,resolved,induced,first_resolved,first_induced,%s", strings.Join(rsMeasures, ","))
	b.line("changes", "arm,vs,metric,mean,sd")
	b.line("decisions", "arm,vs,seeds_lower_bpc,seeds_higher_bpc,seeds_fewer_loops,delta_bpc,accuracy_pp,any_pp,dup4_pp,prediction,greedy_threshold")
	b.line("checks", "model,original_sha256,model_sha256,previous_order_sha256,order_sha256,final_state_sha256")
	b.line("training", "model,additional_step,global_step,lr,train_chars,train_bpc,train_s,dev_bpc,wiki_dev_bpc,book_dev_bpc")
	data := map[string]mpEvalData{}
	rows := map[string][]float64{}
	var ref *mpEvalData
	var docs = [3]string{"Wiki", "Book", "both"}
	for _, s := range seeds {
		var again mpLog
		for _, arm := range mpArms {
			name := pgName(arm, s)
			v := mpReadEval(t, path, name, part)
			if ref == nil {
				ref = &v
			}
			if v.GoldYears != ref.GoldYears {
				t.Fatal("gold years", name)
			}
			data[name] = v
			rows[name] = rsTabulate(t, b, v.rsResult, ref.rsResult)
			for i, source := range docs {
				n, a, z, x := 0, 0, 0, 0
				var tally rsCount
				for j, r := range v.Cases {
					if i != 2 && j/128 != i {
						continue
					}
					tally.add(r, v.Output[j])
					n++
					a += qBool(v.Years[j])
					z += qBool(v.GoldYears[j])
					x += qBool(v.Years[j] && v.GoldYears[j])
				}
				rows[name+"-"+source] = tally.results()
				b.line("years", "%s,%s,%d,%d,%d,%d,%d", name, source, n, a, z, x, a-x)
			}
			if arm == "Base" {
				continue
			}
			run := mpLoadRun(t, path, name)
			if run.Original != data[pgName("Base", s)].Weight || run.Weight != v.Weight || run.Seed != s {
				t.Fatal("weights")
			}
			if arm == "Again" {
				again = run
			} else if again.Order == run.Order || again.OldOrder != run.OldOrder {
				t.Fatal("permutation")
			}
			b.line("checks", "%s,%s,%s,%s,%s,%s", name, run.Original, run.Weight, run.OldOrder, run.Order, run.Checks[len(run.Checks)-1].State)
			for _, block := range run.Checks {
				for _, w := range block.Windows {
					dev := ",,"
					if w.Stop == block.Stop {
						dev = ulFloats([]float64{block.Dev.bpc(), block.Dev[0].bpc(), block.Dev[1].bpc()})
					}
					b.line("training", "%s,%d,%d,%.11g,%d,%.8f,%.4f,%s", name, w.Stop, pgSteps+w.Stop, w.LR, w.Train.N, w.Train.bpc(), w.Seconds, dev)
				}
			}
		}
	}
	for i, arm := range mpArms {
		for _, other := range mpArms[:i] {
			mpContrast(t, b, rows, data, seeds, arm, other)
		}
		if len(seeds) < 3 {
			continue
		}
		for _, source := range docs {
			for j, measure := range rsMeasures {
				var series []float64
				for _, s := range seeds {
					series = append(series, rows[pgName(arm, s)+"-"+source][j])
				}
				x, sd := pgMeanSD(series)
				b.line("overview", "%s,%s,%s,%.8f,%.8f", arm, source, measure, x, sd)
			}
		}
	}
	return b
}
func TestMoreProseSummary(t *testing.T) {
	key := os.Getenv("PROSE_SUMMARY")
	if key == "" {
		t.Skip("PROSE_SUMMARY=all or archive")
	}
	t.Chdir("../..")
	path, seeds := mpRoot, pgSeeds
	if key == "archive" {
		path = mpArchive + "runs/"
	} else if key != "all" {
		seeds = ulSeed(key)
	}
	var checks string
	for _, part := range []string{"test", "reserve"} {
		b := mpSummary(t, path, part, seeds)
		if part == "test" {
			checks = b["checks"].String()
		} else if checks != b["checks"].String() {
			t.Fatal("changed models")
		}
		if key == "archive" {
			for table, buf := range b {
				raw, e := os.ReadFile(mpArchive + part + "/" + table + ".csv")
				mustWiki(e)
				if string(raw) != buf.String() {
					t.Fatal("mismatch", part, table)
				}
			}
		} else {
			b.save(mpRoot + "tables/" + part + "/")
		}
		if len(seeds) == 3 {
			fmt.Print(part, "\n", b["decisions"].String())
		} else {
			fmt.Print(part, "\n", b["scores"].String())
		}
	}
}
