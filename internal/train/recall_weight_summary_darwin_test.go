//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"math"
	"os"
	"slices"
	"testing"
)

var awMetric = []string{"bpc", "accuracy_pct", "seen_bpc", "unseen_bpc", "cycles_pct", "dup4_pct", "prompt4_pct", "pred_weight", "gen_weight", "first_weight", "last_weight"}

func awCombine(t *testing.T, b pgTables, name string, rows []awRecord, mode int, src string) []float64 {
	var totals [5]awScore
	var gen awStory
	for _, r := range rows {
		x := r.Score[mode]
		if x[0].N != ncTail || x[0].N != x[1].N+x[2].N || x[0].Hits != x[1].Hits+x[2].Hits || x[0].Hits != x[3].Hits+x[4].Hits || x[3].N != 16 || x[4].N != 16 {
			t.Fatal("subsets", name)
		}
		for j, z := range x {
			if z.Hits < 0 || z.Hits > z.N || !(z.Bits >= 0 && z.Bits < 1e6 && z.Lambda >= 0 && z.Lambda <= .5*float64(z.N)) || math.Abs(z.Bits-r.Score[0][j].Bits-z.Cost+z.Gain) > 1e-7 {
				t.Fatal("loss", name, j)
			}
			if mode == 1 && j == 2 && math.Abs(z.Bits-r.Score[0][j].Bits+float64(z.N)*math.Log2(.94)) > 1e-7 {
				t.Fatal("unseen penalty", name)
			}
			totals[j].add(z.ncLoss)
			totals[j].Lambda += z.Lambda
		}
		g := r.Generated[mode]
		if g.Dup4 < 0 || g.Dup4 > 61 || g.Event < 0 || g.Event > 1 || len(g.Hash) != 64 || g.Sum < g.First+g.Last-1e-8 || g.Sum > 32 {
			t.Fatal("generation", name)
		}
		gen.Event += g.Event
		gen.Dup4 += g.Dup4
		gen.FromPrompt += g.FromPrompt
		gen.Sum += g.Sum
		gen.First += g.First
		gen.Last += g.Last
	}
	k := awArms[mode]
	var bp [5]float64
	for j, x := range totals {
		if x.N == 0 {
			t.Fatal("empty subset", name, k, src, j)
		}
		bp[j] = x.Bits / float64(x.N)
		b.line("prediction", "%s,%s,%s,%s,%d,%d,%.9f,%.9f,%.9f,%d,%d,%.9f,%.9f", name, k, src, awParts[j], x.N, x.Hits, bp[j], pgPct(x.Hits, x.N), x.Lambda/float64(x.N), x.Better, x.Worse, x.Gain, x.Cost)
	}
	n := len(rows)
	y := totals[0]
	v := []float64{bp[0], pgPct(y.Hits, y.N), bp[1], bp[2], pgPct(gen.Event, n), pgPct(gen.Dup4, 61*n), pgPct(gen.FromPrompt, 61*n), y.Lambda / float64(y.N), gen.Sum / float64(n*64), gen.First / float64(n*16), gen.Last / float64(n*16)}
	b.line("generation", "%s,%s,%s,%d,%d,%d,%d,%d,%.9f,%.9f,%.9f,%.9f,%.9f,%.9f", name, k, src, n, gen.Event, gen.Dup4, gen.FromPrompt, n*61, v[4], v[5], v[6], v[8], v[9], v[10])
	return v
}
func awDecide(n int, fit, miss, loss, seen, acc, loop, dup ncTrend) (string, string, bool, bool) {
	a, b := frDecision(fit, n, .005), frDecision(miss, n, .01)
	safe := n == 3 && loss.mean <= 0 && seen.mean <= .04 && acc.mean >= -.1 && loop.mean <= 2 && dup.mean <= 2
	return a, b, safe, safe && a == "support" && b == "support"
}
func awSummary(t *testing.T, root string, seeds []int, bases []string) pgTables {
	b := pgTables{}
	b.line("prediction", "model,mode,source,subset,n,hits,bpc,accuracy_pct,weight,better,worse,gain_bits,cost_bits")
	b.line("generation", "model,mode,source,n,cycles,dup4,prompt4,windows,cycles_pct,dup4_pct,prompt4_pct,weight,first16,last16")
	b.line("training", "model,train_positions,constant,offset,entropy,peak,memory_mass,similarity,memory_peak,overlap,raw_bpc,key_bpc,fit_bpc,switch_bpc")
	b.line("paired", "model,mode,vs,both,resolved,induced,neither,first_resolved,first_induced")
	b.line("overview", "base,mode,metric,trials,mean,sd")
	b.line("contrasts", "base,mode,vs,metric,trials,mean,sd,down,up")
	b.line("decision", "base,trials,main,unseen,safe,eligible,bpc_vs_fit,unseen_bpc_vs_key,bpc_vs_key,seen_bpc_vs_key,accuracy_pp,cycles_pp,dup4_pp")
	var ref []awRecord
	for _, base := range bases {
		var stats [4][11][]float64
		for _, seed := range seeds {
			name := pgName(base, seed)
			var x awResult
			pgJSON(root+name+"-eval.json", &x)
			f := awReadFit(t, root, name, x.Fit.Weight)
			if f != x.Fit || len(x.Rows) != 2*awN {
				t.Fatal("fit or size", name)
			}
			train := slices.Clone(f.TrainBits[:])
			for i := range train {
				train[i] /= float64(f.Count)
			}
			b.line("training", "%s,%d,%.10f,%s,%s", name, f.Count, f.Fixed, ulFloats(f.Switch[:]), ulFloats(train))
			if ref == nil {
				ref = x.Rows
			}
			for i, r := range x.Rows {
				if r.Hash != ref[i].Hash || len(r.Hash) != 64 {
					t.Fatal("reference", name, i)
				}
				for k := range awArms {
					for j := range awParts {
						if r.Score[k][j].N != ref[i].Score[0][j].N {
							t.Fatal("denominator", name, i)
						}
					}
				}
			}
			for j := 0; j < 3; j++ {
				var z [4]int
				first, other := -1, -1
				for i, r := range x.Rows {
					a, v := r.Generated[j].Event, r.Generated[3].Event
					if a == 1 && v == 0 && first < 0 {
						first = i
					}
					if a == 0 && v == 1 && other < 0 {
						other = i
					}
					z[2*a+v]++
				}
				b.line("paired", "%s,Switch,%s,%d,%d,%d,%d,%d,%d", name, awArms[j], z[3], z[2], z[1], z[0], first, other)
			}
			for k := range awArms {
				for j, source := range pgDocs {
					awCombine(t, b, name, x.Rows[j*awN:(j+1)*awN], k, source)
				}
				for m, y := range awCombine(t, b, name, x.Rows, k, "all") {
					stats[k][m] = append(stats[k][m], y)
				}
			}
		}
		n := len(seeds)
		var diff [3][11]ncTrend
		for k, arm := range awArms {
			for m, s := range awMetric {
				avg, sd := pgMeanSD(stats[k][m])
				b.line("overview", "%s,%s,%s,%d,%.10f,%.10f", base, arm, s, n, avg, sd)
				if k == 3 {
					continue
				}
				z := ncTrendOf(stats[3][m], stats[k][m])
				diff[k][m] = z
				b.line("contrasts", "%s,Switch,%s,%s,%d,%.10f,%.10f,%d,%d", base, arm, s, n, z.mean, z.sd, z.down, z.up)
			}
		}
		fit, key := diff[2][0], diff[1]
		a, z, safe, ok := awDecide(n, fit, key[3], key[0], key[2], key[1], key[4], key[5])
		b.line("decision", "%s,%d,%s,%s,%t,%t,%.9f,%.9f,%.9f,%.9f,%.9f,%.9f,%.9f", base, n, a, z, safe, ok, fit.mean, key[3].mean, key[0].mean, key[2].mean, key[1].mean, key[4].mean, key[5].mean)
	}
	return b
}
func TestRecallWeightSummary(t *testing.T) {
	k := os.Getenv("AW_SUMMARY")
	if k == "" {
		t.Skip("AW_SUMMARY=all")
	}
	t.Chdir("../..")
	seeds, bases, root := pgSeeds, []string{"New", "Calm"}, awRoot
	if k == "archive" {
		root = awArchive + "runs/"
	} else {
		if k != "all" {
			seeds = ulSeed(k)
		}
		if v := os.Getenv("AW_BASE"); v != "" {
			if !slices.Contains(bases, v) {
				t.Fatal(v)
			}
			bases = []string{v}
		}
	}
	b := awSummary(t, root, seeds, bases)
	if k == "archive" {
		for n, tab := range b {
			raw, e := os.ReadFile(awArchive + n + ".csv")
			if e != nil || string(raw) != tab.String() {
				t.Fatal("archive", n)
			}
		}
	} else {
		b.save(awRoot + "tables/")
	}
	fmt.Print(b["decision"].String())
}
