//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"os"
	"slices"
	"testing"
)

var rdMetric = slices.Concat(rpMetric, []string{"second_near_bpc", "second_near_acc", "second_far_bpc", "second_far_acc"})

func rdAggregate(t *testing.T, b pgTables, x rdResult, k, j int) []float64 {
	mode := rdModes[k]
	src := []string{"Wiki", "Book", "all", "BookSame", "BookOther"}[j]
	rows := x.Rows
	if j < 2 {
		rows = rows[j*rdN : (j+1)*rdN]
	} else if j > 2 {
		off := rdN + (j-3)*rdN/2
		rows = rows[off : off+rdN/2]
	}
	n := len(rows)
	cycle, tail, long, near, dup, third, prompt := 0, 0, 0, 0, 0, 0, 0
	for _, r := range rows {
		g := r.Text[k]
		if g.Dup4 < r.Third[k] || g.Dup4 > 125 || g.Cycle < g.Tail || g.Near < qBool(g.Longest >= 12) || len(g.Hash) != 64 {
			t.Fatal("invalid output stats")
		}
		cycle += g.Cycle
		tail += g.Tail
		long += qBool(g.Longest >= 12)
		near += g.Near
		dup += g.Dup4
		third += r.Third[k]
		prompt += g.Prompt4
	}
	windows := n * (frBody - 3)
	v := []float64{pgPct(cycle, n), pgPct(tail, n), pgPct(long, n), pgPct(near, n), pgPct(dup, windows), pgPct(third, windows)}
	b.line("generation", "%s,%s,%s,%d,%d,%d,%d,%d,%d,%d,%d,%.8f,%.8f,%.8f,%.8f,%.8f,%.8f", x.Name, mode, src, n, cycle, tail, long, near, dup, third, windows, v[0], v[1], v[2], v[3], v[4], v[5])
	b.line("opening", "%s,%s,%s,%d,%d,%.8f", x.Name, mode, src, prompt, windows, pgPct(prompt, windows))
	if k == 4 {
		return v
	}
	for p, part := range rdParts {
		count, hits, bits := 0, 0, 0.
		for _, r := range rows {
			score := r.Score[p]
			count += score.Count
			hits += score.Correct[k]
			bits += score.Bits[k]
		}
		if count == 0 {
			if j == 2 {
				t.Fatal("empty subset", part)
			}
			b.line("prediction", "%s,%s,%s,%s,0,0,0,,", x.Name, mode, src, part)
			continue
		}
		acc, bpc := pgPct(hits, count), bits/float64(count)
		b.line("prediction", "%s,%s,%s,%s,%d,%d,%.9f,%.9f,%.8f", x.Name, mode, src, part, count, hits, bits, bpc, acc)
		v = append(v, bpc, acc)
	}
	return v
}
func rdExamples(t *testing.T, b pgTables, v rdResult) {
	var index [4]int
	for j := range index {
		index[j] = -1
	}
	for i, x := range v.Rows {
		y := x.Score
		if y[0].Count != frBody || y[1].Count != y[2].Count+y[3].Count || y[1].Count != x.Text[4].Dup4 || y[3].Count != x.Third[4] || y[1].Count+y[5].Count != frBody || y[2].Count != y[6].Count+y[7].Count {
			t.Fatal("teacher counts", v.Name, i)
		}
		for k := range 4 {
			if y[0].Correct[k] != y[1].Correct[k]+y[5].Correct[k] || y[1].Correct[k] != y[2].Correct[k]+y[3].Correct[k] || y[2].Correct[k] != y[6].Correct[k]+y[7].Correct[k] {
				t.Fatal("hits")
			}
		}
		for k, pos := range x.First {
			if pos >= 0 && index[k] < 0 {
				index[k] = i*frBody + pos
			}
		}
		if x.Text[3].Cycle < x.Text[1].Cycle && index[2] < 0 {
			index[2] = i
		}
		if x.Text[3].Cycle > x.Text[1].Cycle && index[3] < 0 {
			index[3] = i
		}
	}
	b.line("examples", "%s,%d,%d,%d,%d", v.Name, index[0], index[1], index[2], index[3])
}

func rdSummarize(t *testing.T, root string, seeds []int) pgTables {
	b := pgTables{}
	b.line("generation", "model,mode,source,n,cycles,tails,repeat12,near12,dup4,third4,windows,cycle_pct,tail_pct,repeat12_pct,near12_pct,dup4_pct,third4_pct")
	b.line("prediction", "model,mode,source,part,n,hits,bits,bpc,accuracy_pct")
	b.line("examples", "model,first_corrected_position,first_lost_position,first_resolved_row,first_induced_row")
	b.line("overview", "mode,metric,trials,mean,sd")
	b.line("contrasts", "mode,vs,metric,trials,mean,sd,up,down")
	b.line("decision", "trials,reuse,loops,reverse_control,safe,eligible,reuse_vs_mix_pp,cycles_vs_once_pp,cycles_vs_near_pp")
	b.line("opening", "model,mode,source,prompt4,windows,pct")
	b.line("paired", "model,reference,far,resolved,induced,both,neither")
	var reference []rdLine
	var stats [5][22][]float64
	for _, seed := range seeds {
		name := pgName("Calm", seed)
		var x rdResult
		pgJSON(root+name+"-eval.json", &x)
		if x.Input != rdInput || x.Name != name || len(x.Weight) != 64 || len(x.Rows) != 2*rdN {
			t.Fatal("summary input")
		}
		if reference == nil {
			reference = x.Rows
		}
		for j, r := range x.Rows {
			if r.Digest != reference[j].Digest || r.Text[4] != reference[j].Text[4] || len(r.Digest) != 64 {
				t.Fatal("reference")
			}
			for k, q := range r.Score {
				if q.Count != reference[j].Score[k].Count {
					t.Fatal("subset")
				}
			}
		}
		rdExamples(t, b, x)
		for j := range 3 {
			var counts [4]int
			for _, r := range x.Rows {
				counts[2*r.Text[j].Cycle+r.Text[3].Cycle]++
			}
			b.line("paired", "%s,%s,Far,%d,%d,%d,%d", name, rdModes[j], counts[2], counts[1], counts[3], counts[0])
		}
		for k := range rdModes {
			for j := range 5 {
				sums := rdAggregate(t, b, x, k, j)
				if j == 2 {
					for m, y := range sums {
						stats[k][m] = append(stats[k][m], y)
					}
				}
			}
		}
	}
	n := len(seeds)
	for k, mode := range rdModes {
		for j, metric := range rdMetric {
			if len(stats[k][j]) == 0 {
				continue
			}
			m, s := pgMeanSD(stats[k][j])
			b.line("overview", "%s,%s,%d,%.9f,%.9f", mode, metric, n, m, s)
		}
	}
	var diff [4][4][22]ncTrend
	for k := 1; k <= 3; k++ {
		for a := 0; a < k; a++ {
			for j, metric := range rdMetric {
				z := ncTrendOf(stats[k][j], stats[a][j])
				diff[k][a][j] = z
				b.line("contrasts", "%s,%s,%s,%d,%.9f,%.9f,%d,%d", rdModes[k], rdModes[a], metric, n, z.mean, z.sd, z.up, z.down)
			}
		}
	}
	rdDecision(b, diff[3], n)
	return b
}
func rdDecision(b pgTables, v [4][22]ncTrend, n int) {
	reuse, loops, control := v[0][9], v[1][0], v[2][0]
	a := frDecision(ncTrend{mean: -reuse.mean, down: reuse.up, up: reuse.down}, n, 5)
	p, q := frDecision(loops, n, 5), frDecision(control, n, 5)
	safe := n == 3 && rpGuard(v[0][:])
	b.line("decision", "%d,%s,%s,%s,%t,%t,%.9f,%.9f,%.9f", n, a, p, q, safe, safe && a == "support" && p == "support" && q == "support", reuse.mean, loops.mean, control.mean)
}
func TestReuseDistanceSummary(t *testing.T) {
	k := os.Getenv("RD_SUMMARY")
	if k == "" {
		t.Skip("RD_SUMMARY=all")
	}
	t.Chdir("../..")
	seeds, root := pgSeeds, rdRoot
	if k == "archive" {
		root = rdArchive + "runs/"
	} else if k != "all" {
		seeds = ulSeed(k)
	}
	b := rdSummarize(t, root, seeds)
	if k == "archive" {
		for name, tab := range b {
			old, e := os.ReadFile(rdArchive + name + ".csv")
			if e != nil || string(old) != tab.String() {
				t.Fatal("archive", name, e)
			}
		}
	} else {
		b.save(rdRoot + "tables/")
	}
	fmt.Print(b["decision"].String())
}

func TestReuseDistanceRules(t *testing.T) {
	var d [4][22]ncTrend
	d[0][9] = ncTrend{mean: 5, up: 2}
	d[1][0] = ncTrend{mean: -5, down: 2}
	d[2][0] = ncTrend{mean: -5, down: 2}
	check := func(n int, want string) {
		t.Helper()
		b := pgTables{}
		rdDecision(b, d, n)
		if b["decision"].String() != want {
			t.Fatal(b["decision"].String())
		}
	}
	check(3, "3,support,support,support,true,true,5.000000000,-5.000000000,-5.000000000\n")
	check(2, "2,pending,pending,pending,false,false,5.000000000,-5.000000000,-5.000000000\n")
	d[0][0].mean = 5.01
	check(3, "3,support,support,support,false,false,5.000000000,-5.000000000,-5.000000000\n")
	d[2][0] = ncTrend{mean: 5, up: 2}
	check(3, "3,support,support,against,false,false,5.000000000,-5.000000000,5.000000000\n")
}
