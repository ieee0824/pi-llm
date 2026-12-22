//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

func pgAllArms() []string { return append(slices.Clone(pgArms), "Fine", "FineRandom") }

const pgArchive = "experiments/2026-12-21-prune-grow/"

func pgJSON(path string, r any) {
	b, e := os.ReadFile(path)
	mustWiki(e)
	mustWiki(json.Unmarshal(b, r))
}

func pgCSV(t *testing.T, path string, cols int) [][]string {
	t.Helper()
	f, e := os.Open(path)
	mustWiki(e)
	defer f.Close()
	reader := csv.NewReader(bufio.NewReader(f))
	reader.FieldsPerRecord = cols
	x, e := reader.ReadAll()
	if e != nil || len(x) < 2 {
		t.Fatal(path, len(x), e)
	}
	return x[1:]
}

// Recreate all numerators from per-window and per-completion records.
// Keep the CPU as the preregistered primary score even on a near tie.
func pgCrossCheck(t *testing.T, root string, r pgResult, n int) {
	var v pgResult
	raw := pgCSV(t, root+r.Name+"-scores.csv", 10)
	if len(raw) != n*2 {
		t.Fatal("labels", r.Name)
	}
	for i, row := range raw {
		k := i / n
		if row[0] != pgDocs[k] || qInt(row[1]) != i%n || qInt(row[2]) != pgLength {
			t.Fatal(r.Name, i)
		}
		v.CPU[k].N += pgLength
		v.Metal[k].N += pgLength
		v.CPU[k].Hits += qInt(row[3])
		v.Metal[k].Hits += qInt(row[4])
		v.CPU[k].Bits += qFloat(row[5])
		v.Metal[k].Bits += qFloat(row[6])
		v.Parity.N += pgLength
		v.Parity.Max = max(v.Parity.Max, qFloat(row[7]))
		v.Parity.Classification += qInt(row[8])
		v.Parity.Large += qInt(row[9])
	}
	for k := range pgDocs {
		for _, xy := range [][2]pgRate{{r.CPU[k], v.CPU[k]}, {r.Metal[k], v.Metal[k]}} {
			a, b := xy[0], xy[1]
			if a.N != b.N || a.Hits != b.Hits || math.Abs(a.Bits-b.Bits) > 1e-6 {
				t.Fatal("score", r.Name, k)
			}
		}
	}
	if v.Parity.N != r.Parity.N || math.Abs(v.Parity.Max-r.Parity.Max) > 1e-8 || v.Parity.Classification != r.Parity.Classification || v.Parity.Large != r.Parity.Large {
		t.Fatal("parity", r.Name)
	}
	raw = pgCSV(t, root+r.Name+"-cycles.csv", 10)
	if len(raw) != 2*128*5 {
		t.Fatal("missing continuations", r.Name)
	}
	for i, row := range raw {
		doc, j := i/(128*5), (i/5)%128
		if row[0] != pgDocs[doc] || qInt(row[1]) != j || len(row[9]) != 64 {
			t.Fatal("wrong prefix", r.Name, i)
		}
		rr := &v.Original[doc]
		if i%5 == 0 {
			if row[2] != "original" || qInt(row[4]) != 48 {
				t.Fatal(row)
			}
		} else {
			policy, h := ((i%5)-1)/2, ((i%5)-1)%2
			if row[2] != pgSelectors[policy].name || qInt(row[3]) != 1101+doc*2000+j || qInt(row[4]) != pgHorizons[h] {
				t.Fatal(row)
			}
			rr = &v.Generation[doc][policy][h]
		}
		period := qInt(row[5])
		if period > 16 || period < 0 || qInt(row[6]) > qInt(row[4]) || period > 0 && qInt(row[6]) < max(6, period*3) {
			t.Fatal(row)
		}
		rr.Count++
		rr.Cycles += qBool(period > 0)
		rr.Single += qBool(period == 1)
		rr.Dup2 += qInt(row[7])
		rr.Dup4 += qInt(row[8])
	}
	if v.Original != r.Original || v.Generation != r.Generation {
		t.Fatal("generation", r.Name)
	}
}

func pgMeanSD(values []float64) (float64, float64) {
	var sum, ss float64
	for _, v := range values {
		sum += v
	}
	avg := sum / float64(len(values))
	for _, v := range values {
		ss += (v - avg) * (v - avg)
	}
	return avg, math.Sqrt(ss / float64(max(1, len(values)-1)))
}

func pgBoth(r [2]pgRepeat) pgRepeat {
	a, b := r[0], r[1]
	return pgRepeat{a.Count + b.Count, a.Cycles + b.Cycles, a.Single + b.Single, a.Dup2 + b.Dup2, a.Dup4 + b.Dup4}
}
func pgGen(r pgResult, sel, h int) pgRepeat {
	return pgBoth([2]pgRepeat{r.Generation[0][sel][h], r.Generation[1][sel][h]})
}
func pgPct(h, n int) float64 { return float64(h) * 100 / float64(n) }

func pgMeasures(r pgResult) [9]float64 {
	var a [9]float64
	a[0] = r.CPU.bpc()
	a[1] = r.CPU[0].bpc()
	a[2] = r.CPU[1].bpc()
	a[3] = pgPct(r.CPU[0].Hits+r.CPU[1].Hits, r.Parity.N)
	for i := range 2 {
		for h := range 2 {
			v := pgGen(r, i, h)
			a[4+2*i+h] = pgPct(v.Cycles, v.Count)
		}
	}
	a[8] = pgPct(pgGen(r, 0, 0).Dup4, 256*45)
	return a
}

type pgTables map[string]*strings.Builder

func (b pgTables) line(file, format string, args ...any) {
	if b[file] == nil {
		b[file] = new(strings.Builder)
	}
	fmt.Fprintf(b[file], format+"\n", args...)
}
func (b pgTables) save(dir string) {
	mustWiki(os.MkdirAll(dir, 0755))
	for name, w := range b {
		mustWiki(os.WriteFile(dir+name+".csv", []byte(w.String()), 0644))
	}
}

func pgGeneration(b pgTables, split, arm string, seed int, r pgResult) {
	for _, k := range []int{0, 1, 2} {
		doc := []string{"Wiki", "Book", "both"}[k]
		emit := func(rule string, v pgRepeat, n int) {
			b.line("generation", "%s,%s,%d,%s,%s,%d,%d,%d,%d,%.8f,%.8f,%.8f", split, arm, seed, doc, rule, n, v.Count, v.Cycles, v.Single, pgPct(v.Cycles, v.Count), pgPct(v.Dup2, v.Count*(n-1)), pgPct(v.Dup4, v.Count*(n-3)))
		}
		for j, policy := range pgSelectors {
			for h, n := range pgHorizons {
				x := pgGen(r, j, h)
				if k < 2 {
					x = r.Generation[k][j][h]
				}
				emit(policy.name, x, n)
			}
		}
		if arm == "Small" && seed == pgSeeds[0] {
			v := pgBoth(r.Original)
			if k < 2 {
				v = r.Original[k]
			}
			b.line("original", "%s,%s,%d,%d,%d,%.8f,%.8f,%.8f", split, doc, v.Count, v.Cycles, v.Single, pgPct(v.Cycles, v.Count), pgPct(v.Dup2, v.Count*47), pgPct(v.Dup4, v.Count*45))
		}
	}
}

func pgTraining(t *testing.T, b pgTables, arm string, r pgLog) {
	pgOrigins(t, b, arm, r)
	var time, changes, params float64
	var n, cal int
	if r.F != 320 && arm != "Small" || r.F != 128 && arm == "Small" || len(r.Intervals) != 48 || r.Step != pgSteps {
		t.Fatal("wrong schedule", arm)
	}
	for i, v := range r.Intervals {
		if v.Stop != (i+1)*256 || v.Params != 538692+1440*v.Width || v.Train.N != 256*512 || v.Params > 1000000 || v.LR != pgLR(v.Stop) {
			t.Fatal("wrong training", r.Name, i)
		}
		time += v.Seconds
		params += float64(v.Params) * float64(v.Train.N)
		n += v.Train.N
		b.line("updates", "%s,%d,%d,%d,%d,%.10g,%d,%d,%.8f,%.5f", arm, r.Seed, v.Stop, v.Width, v.Params, v.LR, v.Train.N, v.Train.Hits, v.Train.bpc(), v.Seconds)
	}
	for _, v := range r.Checks {
		if v.Dev[0].N != 4096 || v.Dev[1].N != 4096 {
			t.Fatal("dev units")
		}
		b.line("learning", "%s,%d,%d,%s,%d,%.9f,%.9f,%.9f", arm, r.Seed, v.Step, v.Phase, v.Width, v.Dev.bpc(), v.Dev[0].bpc(), v.Dev[1].bpc())
	}
	for _, v := range r.Changes {
		changes += v.Cost
		b.line("events", "%s,%d,%d,%s,%d,%d,%.6f,%.6f,%.10g", arm, r.Seed, v.Step, v.Operation, v.Before, v.After, v.Cost, v.Audit, v.IdentityMax)
		if v.Operation == "grow" {
			if v.IdentityMax != 0 || v.After <= v.Before {
				t.Fatal("growth", r.Name)
			}
			continue
		}
		picked := arm == "PruneGrow" || arm == "Fine"
		if picked {
			cal += (len(v.Tried) + 2) * pgBatches * 512
		}
		accepted := 0
		for i, x := range v.Tried {
			selected := v.Before-v.After == x.Dropped
			if picked && (selected != pgAccept(v.Guard, x.Loss) || selected && i != len(v.Tried)-1) {
				t.Fatal("guard", r.Name, v.Step)
			}
			if selected {
				accepted++
			}
			b.line("candidates", "%s,%d,%d,%d,%d,%t,%.9f,%.9f,%.9f,%.9f", arm, r.Seed, v.Step, v.Before, x.Dropped, selected, v.Guard[0].bpc(), v.Guard[1].bpc(), x.Loss[0].bpc()-v.Guard[0].bpc(), x.Loss[1].bpc()-v.Guard[1].bpc())
		}
		if accepted != qBool(v.Before > v.After) {
			t.Fatal("count mismatch", r.Name)
		}
		var before, post, retrained pgCheck
		for _, ch := range r.Checks {
			switch {
			case ch.Step == v.Step && ch.Phase == "trained":
				before = ch
			case ch.Step == v.Step && ch.Phase == "prune":
				post = ch
			case ch.Step == v.Step+1024 && ch.Phase == "trained":
				retrained = ch
			}
		}
		if before.Width != v.Before || post.Width != v.After || retrained.Width != v.After {
			t.Fatal("phase mismatch", r.Name)
		}
		b.line("recovery", "%s,%d,%d,%d,%d,%.9f,%.9f,%.9f,%.9f,%.9f", arm, r.Seed, v.Step, v.Before, v.Before-v.After, before.Dev.bpc(), post.Dev.bpc(), retrained.Dev.bpc(), post.Dev.bpc()-before.Dev.bpc(), retrained.Dev.bpc()-before.Dev.bpc())
	}
	b.line("timing", "%s,%d,%d,%d,%.2f,%.4f,%.4f,%.4f,%d", arm, r.Seed, n, 538692+1440*r.F, params/float64(n), time, changes, time+changes, cal)
}

var pgCols = []string{"bpc", "wiki_bpc", "book_bpc", "acc_pct", "cycle48_pct", "cycle128_pct", "sample48_pct", "sample128_pct", "greedy_dup4_48_pct"}

func pgDataHeaders(b pgTables) {
	b.line("events", "arm,seed,step,action,before,after,operation_seconds,audit_seconds,grow_max_logit_change")
	b.line("origin", "arm,seed,step,total_channels,added_last_time,removed,removed_new,removed_older,random_expected_new,available_new_pct,removed_new_pct")
	b.line("candidates", "arm,seed,step,before,attempted_per_layer,selected,guard_wiki_bpc,guard_book_bpc,change_wiki_bpc,change_book_bpc")
	b.line("recovery", "arm,seed,step,before,dropped_per_layer,dev_before,dev_after,dev_relearned,immediate_delta,relearned_minus_before")
	b.line("timing", "arm,seed,targets,final_parameters,mean_parameters,adamw_training_seconds,operation_seconds,total_seconds,extra_selection_targets")
	b.line("learning", "arm,seed,step,phase,width,dev_bpc,wiki_bpc,book_bpc")
	b.line("updates", "arm,seed,step,width,params,last_lr,targets,hits,train_bpc,seconds")
	b.line("generation", "split,arm,seed,source,policy,length,n,cycles,single,cycle_pct,dup2_pct,dup4_pct")
	b.line("original", "split,source,n,cycles,single,cycle_pct,dup2_pct,dup4_pct")
	b.line("parity", "split,arm,seed,labels,cpu_hits,metal_hits,cpu_bpc,metal_bpc,mean_absolute_bit_delta,max_bit_delta,hit_differences,loss_flags")
	b.line("scores", "split,arm,seed,"+strings.Join(pgCols, ","))
	var cols []string
	for _, s := range pgCols {
		cols = append(cols, "mean_"+s, "sd_"+s)
	}
	b.line("overview", "split,arm,runs,"+strings.Join(cols, ","))
	b.line("difference", "split,arm,ref,seed,bpc_diff,accuracy_pp,cycle48_pp,cycle128_pp,sample48_pp")
	b.line("paired", "split,arm,ref,mean_bpc_diff,sd_bpc_diff,lower_bpc_runs,mean_cycle48_pp,sd_cycle48_pp,lower_cycle_runs,prediction,cycles")
}

func pgCompare(b pgTables, split string, arms []string, rows map[string][][9]float64) {
	for _, arm := range arms {
		partial := []string{split, arm, fmt.Sprint(len(rows[arm]))}
		for j := range pgCols {
			var values []float64
			for _, a := range rows[arm] {
				values = append(values, a[j])
			}
			mean, sd := pgMeanSD(values)
			partial = append(partial, fmt.Sprintf("%.8f", mean), fmt.Sprintf("%.8f", sd))
		}
		b.line("overview", strings.Join(partial, ","))
	}
	for _, pair := range [][2]string{
		{"PruneGrow", "Grow"}, {"PruneGrow", "Target"}, {"PruneGrow", "Random"}, {"Grow", "Target"}, {"Target", "Small"},
		{"Fine", "PruneGrow"}, {"Fine", "Grow"}, {"Fine", "Target"}, {"Fine", "FineRandom"},
	} {
		arm, ref := pair[0], pair[1]
		if len(rows[arm]) == 0 {
			continue
		}
		var bpc, cycles []float64
		wins, losses, less, more := 0, 0, 0, 0
		for i, seed := range pgSeeds {
			x, y := rows[arm][i], rows[ref][i]
			l, p := x[0]-y[0], x[4]-y[4]
			bpc = append(bpc, l)
			cycles = append(cycles, p)
			wins += qBool(l < 0)
			losses += qBool(l > 0)
			less += qBool(p < 0)
			more += qBool(p > 0)
			b.line("difference", "%s,%s,%s,%d,%.8f,%.8f,%.8f,%.8f,%.8f", split, arm, ref, seed, l, x[3]-y[3], p, x[5]-y[5], x[6]-y[6])
		}
		mean, sd := pgMeanSD(bpc)
		cm, cs := pgMeanSD(cycles)
		lossVerdict, cycleVerdict := "undecided", "undecided"
		if mean <= -.02 && wins >= 2 {
			lossVerdict = "better"
		} else if mean >= .02 && losses >= 2 {
			lossVerdict = "worse"
		}
		if cm <= -5 && less >= 2 && mean <= .02 {
			cycleVerdict = "better"
		} else if cm >= 5 && more >= 2 && mean >= -.02 {
			cycleVerdict = "worse"
		}
		b.line("paired", "%s,%s,%s,%.8f,%.8f,%d,%.8f,%.8f,%d,%s,%s", split, arm, ref, mean, sd, wins, cm, cs, less, lossVerdict, cycleVerdict)
	}
}

func pgMatched(t *testing.T, logs map[string]pgLog, extra bool) {
	for _, s := range pgSeeds {
		init := logs[pgName("Small", s)]
		for _, arm := range pgAllArms() {
			a, ok := logs[pgName(arm, s)]
			if !ok && !extra {
				continue
			}
			if a.Order != init.Order || a.Seed != s {
				t.Fatal("order", arm, s)
			}
			if arm != "Target" && !slices.Equal(a.Intervals[:8], init.Intervals[:8]) {
				t.Fatal("prefix", a.Name)
			}
			if arm == "Random" || arm == "FineRandom" {
				ref := "PruneGrow"
				if arm == "FineRandom" {
					ref = "Fine"
				}
				b := logs[pgName(ref, s)]
				for j, v := range a.Intervals {
					if v.Width != b.Intervals[j].Width {
						t.Fatal("unmatched size", a.Name, v.Stop)
					}
				}
			}
			if arm == "Fine" || arm == "FineRandom" {
				ref := "PruneGrow"
				if arm == "FineRandom" {
					ref = "Random"
				}
				main := logs[pgName(ref, s)]
				first := pgSteps
				for _, v := range main.Changes {
					if v.Operation == "prune" && v.Before == v.After {
						first = v.Step
						break
					}
				}
				if !slices.Equal(a.Intervals[:first/256], main.Intervals[:first/256]) || first == pgSteps && a.WeightHash != main.WeightHash {
					t.Fatal("shared trajectory", a.Name)
				}
			}
		}
	}
}

func TestPruneGrowSummary(t *testing.T) {
	scope := os.Getenv("PG_SUMMARY")
	if scope == "" {
		t.Skip("PG_SUMMARY=main, all or archive")
	}
	if !slices.Contains([]string{"main", "all", "archive"}, scope) {
		t.Fatal(scope)
	}
	t.Chdir("../..")
	src, dst := pgRoot, pgRoot+"tables/"
	if scope == "archive" {
		src = pgArchive + "runs/"
		dst = t.TempDir() + "/"
	}
	b := pgTables{}
	pgDataHeaders(b)
	logs := map[string]pgLog{}
	for _, split := range []string{"test", "reserve"} {
		arms := pgArms
		suffix := ""
		if split == "reserve" {
			if scope == "main" {
				continue
			}
			arms = pgAllArms()
			suffix = "-reserve"
		}
		var reference [2]pgRepeat
		rows := map[string][][9]float64{}
		for _, arm := range arms {
			for _, seed := range pgSeeds {
				name := pgName(arm, seed)
				if _, ok := logs[name]; !ok {
					var log pgLog
					pgJSON(src+name+"-progress.json", &log)
					if log.Name != name || log.Seed != seed {
						t.Fatal("wrong model", name)
					}
					logs[name] = log
					pgTraining(t, b, arm, log)
				}
				var r pgResult
				pgJSON(src+name+suffix+"-final.json", &r)
				if r.Name != name+suffix || r.ModelSHA != logs[name].WeightHash {
					t.Fatal("wrong result", name)
				}
				pgCrossCheck(t, src, r, pgQuantity(split))
				if reference[0].Count == 0 {
					reference = r.Original
				} else if reference != r.Original {
					t.Fatal("different text", r.Name)
				}
				pgGeneration(b, split, arm, seed, r)
				v := pgMeasures(r)
				rows[arm] = append(rows[arm], v)
				a := []string{split, arm, fmt.Sprint(seed)}
				for _, x := range v {
					a = append(a, fmt.Sprintf("%.8f", x))
				}
				b.line("scores", strings.Join(a, ","))
				p := r.Parity
				b.line("parity", "%s,%s,%d,%d,%d,%d,%.8f,%.8f,%.9f,%.9f,%d,%d", split, arm, seed, p.N, r.CPU[0].Hits+r.CPU[1].Hits, r.Metal[0].Hits+r.Metal[1].Hits, r.CPU.bpc(), r.Metal.bpc(), p.Absolute/float64(p.N), p.Max, p.Classification, p.Large)
			}
		}
		pgCompare(b, split, arms, rows)
	}
	pgMatched(t, logs, scope != "main")
	b.save(dst)
	if scope == "archive" {
		for name := range b {
			if pgHash(t, dst+name+".csv") != pgHash(t, pgArchive+name+".csv") {
				t.Fatal("archive mismatch", name)
			}
		}
	}
	fmt.Print(b["overview"].String())
	fmt.Print(b["paired"].String())
}

func TestPruneGrowDecision(t *testing.T) {
	rate := func(w, b float64) pgLoss { return pgLoss{{N: 100, Bits: w * 100}, {N: 100, Bits: b * 100}} }
	base := rate(6, 5)
	for _, r := range []struct {
		l    pgLoss
		want bool
	}{
		{rate(6.02999, 5.02999), true}, {rate(6.03036, 5.0225), false},
		{rate(5.98, 5.031), false}, {rate(5.91, 4.99), true}, {pgLoss{}, false},
	} {
		if pgAccept(base, r.l) != r.want {
			t.Fatal(r)
		}
	}
	for i, gr := range [][]int{{16, 8}, {24, 8}, {32, 16, 8}} {
		if !slices.Equal(pgDrops(128+64*i), gr) {
			t.Fatal(i)
		}
	}
	if math.Abs(pgLR(pgSteps)-.00007) > 1e-10 || math.Abs(pgLR(256)-.0007) > 1e-10 || pgLR(1) <= 0 {
		t.Fatal("endpoints")
	}
	for step := 257; step <= pgSteps; step++ {
		if pgLR(step) > pgLR(step-1) {
			t.Fatal("schedule reset", step)
		}
	}
	m, sd := pgMeanSD([]float64{2, 4, 6})
	if m != 4 || sd != 2 {
		t.Fatal(m, sd)
	}
}

// Exploratory: within a layer, all new channels form a suffix immediately
// after growth. No reordering happens between growth and the next pruning.
func pgOrigins(t *testing.T, b pgTables, arm string, r pgLog) {
	boundary := -1
	for _, v := range r.Changes {
		if v.Operation == "grow" {
			boundary = v.Before
			continue
		}
		if boundary < 0 || v.After == v.Before {
			continue
		}
		if boundary >= v.Before || boundary < 1 {
			t.Fatal("unreachable growth boundary", r.Name)
		}
		total, recent, removed, newRemoved := 5*v.Before, 5*(v.Before-boundary), 5*(v.Before-v.After), 0
		for i, ranking := range v.Rank {
			order := slices.Sorted(slices.Values(ranking))
			if len(ranking) != v.Before {
				t.Fatal("missing ranks", r.Name, i)
			}
			for j, x := range order {
				if j != x {
					t.Fatal("duplicate channel", r.Name, i, x)
				}
			}
			for _, index := range ranking[:v.Before-v.After] {
				if index >= boundary {
					newRemoved++
				}
			}
		}
		b.line("origin", "%s,%d,%d,%d,%d,%d,%d,%d,%.4f,%.5f,%.5f", arm, r.Seed, v.Step, total, recent, removed, newRemoved, removed-newRemoved, float64(removed*recent)/float64(total), pgPct(recent, total), pgPct(newRemoved, removed))
	}
}
