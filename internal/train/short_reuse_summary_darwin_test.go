//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"os"
	"slices"
	"testing"
)

var rpMetric = []string{"cycle", "tail", "repeat12", "near12", "dup4", "third4", "bpc", "accuracy", "reuse_bpc", "reuse_acc", "second_bpc", "second_acc", "third_bpc", "third_acc", "kanji2_bpc", "kanji2_acc", "novel_bpc", "novel_acc"}

func rpAggregate(t *testing.T, b pgTables, x rpResult, k, j int) []float64 {
	mode := rpModes[k]
	src := []string{"Wiki", "Book", "all"}[j]
	rows := x.Rows
	if j < 2 {
		rows = rows[j*rpN : (j+1)*rpN]
	}
	n := len(rows)
	cycle, tail, long, near, dup, third := 0, 0, 0, 0, 0, 0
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
	}
	windows := n * (frBody - 3)
	v := []float64{pgPct(cycle, n), pgPct(tail, n), pgPct(long, n), pgPct(near, n), pgPct(dup, windows), pgPct(third, windows)}
	b.line("generation", "%s,%s,%s,%d,%d,%d,%d,%d,%d,%d,%d,%.8f,%.8f,%.8f,%.8f,%.8f,%.8f", x.Name, mode, src, n, cycle, tail, long, near, dup, third, windows, v[0], v[1], v[2], v[3], v[4], v[5])
	if k == 4 {
		return v
	}
	for p, part := range rpParts {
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
func rpGuard(x []ncTrend) bool {
	return x[0].mean <= 5 && x[2].mean <= 3 && x[4].mean <= 10 && x[6].mean <= .01 && x[7].mean >= -.25
}
func rpExamples(t *testing.T, b pgTables, v rpResult) {
	var index [4]int
	for j := range index {
		index[j] = -1
	}
	for i, x := range v.Rows {
		y := x.Score
		if y[0].Count != frBody || y[1].Count != y[2].Count+y[3].Count || y[1].Count != x.Text[4].Dup4 || y[3].Count != x.Third[4] || y[1].Count+y[5].Count != frBody {
			t.Fatal("teacher counts", v.Name, i)
		}
		for k := range 4 {
			if y[0].Correct[k] != y[1].Correct[k]+y[5].Correct[k] || y[1].Correct[k] != y[2].Correct[k]+y[3].Correct[k] {
				t.Fatal("hits")
			}
		}
		for k, pos := range x.First {
			if pos >= 0 && index[k] < 0 {
				index[k] = i*frBody + pos
			}
		}
		if x.Third[3] < x.Third[2] && index[2] < 0 {
			index[2] = i
		}
		if x.Third[3] > x.Third[2] && index[3] < 0 {
			index[3] = i
		}
	}
	b.line("examples", "%s,%d,%d,%d,%d", v.Name, index[0], index[1], index[2], index[3])
}

func rpSummarize(t *testing.T, root string, seeds []int) pgTables {
	b := pgTables{}
	b.line("generation", "model,mode,source,n,cycles,tails,repeat12,near12,dup4,third4,windows,cycle_pct,tail_pct,repeat12_pct,near12_pct,dup4_pct,third4_pct")
	b.line("prediction", "model,mode,source,part,n,hits,bits,bpc,accuracy_pct")
	b.line("examples", "model,first_corrected_position,first_lost_position,first_decreased_row,first_increased_row")
	b.line("overview", "mode,metric,trials,mean,sd")
	b.line("contrasts", "mode,vs,metric,trials,mean,sd,up,down")
	b.line("decision", "trials,reuse,thirds,once_safe,late_safe,once_eligible,reuse_vs_mix_pp,third_vs_late_pp")
	var reference []rpLine
	var stats [5][18][]float64
	for _, seed := range seeds {
		name := pgName("Calm", seed)
		var x rpResult
		pgJSON(root+name+"-eval.json", &x)
		if x.Input != rpInput || x.Name != name || len(x.Weight) != 64 || len(x.Rows) != 2*rpN {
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
		rpExamples(t, b, x)
		for k := range rpModes {
			for j := range 3 {
				sums := rpAggregate(t, b, x, k, j)
				if j == 2 {
					for m, y := range sums {
						stats[k][m] = append(stats[k][m], y)
					}
				}
			}
		}
	}
	n := len(seeds)
	for k, mode := range rpModes {
		for j, metric := range rpMetric {
			if len(stats[k][j]) == 0 {
				continue
			}
			m, s := pgMeanSD(stats[k][j])
			b.line("overview", "%s,%s,%d,%.9f,%.9f", mode, metric, n, m, s)
		}
	}
	var diff [4][4][18]ncTrend
	for k := 1; k <= 3; k++ {
		for a := 0; a < k; a++ {
			for j, metric := range rpMetric {
				z := ncTrendOf(stats[k][j], stats[a][j])
				diff[k][a][j] = z
				b.line("contrasts", "%s,%s,%s,%d,%.9f,%.9f,%d,%d", rpModes[k], rpModes[a], metric, n, z.mean, z.sd, z.up, z.down)
			}
		}
	}
	reuse, thirds := diff[3][1][9], diff[3][2][5]
	better := frDecision(ncTrend{mean: -reuse.mean, down: reuse.up, up: reuse.down}, n, 5)
	fewer := frDecision(thirds, n, 2)
	once, late := n == 3 && rpGuard(diff[3][1][:]), n == 3 && rpGuard(diff[2][1][:])
	b.line("decision", "%d,%s,%s,%t,%t,%t,%.9f,%.9f", n, better, fewer, once, late, once && better == "support" && fewer == "support", reuse.mean, thirds.mean)
	return b
}
func TestShortReuseSummary(t *testing.T) {
	k := os.Getenv("RP_SUMMARY")
	if k == "" {
		t.Skip("RP_SUMMARY=all")
	}
	t.Chdir("../..")
	seeds, root := pgSeeds, rpRoot
	if k == "archive" {
		root = rpArchive + "runs/"
	} else if k != "all" {
		seeds = ulSeed(k)
	}
	b := rpSummarize(t, root, seeds)
	if k == "archive" {
		for name, tab := range b {
			old, e := os.ReadFile(rpArchive + name + ".csv")
			if e != nil || string(old) != tab.String() {
				t.Fatal("archive", name, e)
			}
		}
	} else {
		b.save(rpRoot + "tables/")
	}
	fmt.Print(b["decision"].String())
}
func TestShortReuseRules(t *testing.T) {
	// Independent count for every candidate suffix on binary strings.
	for n := 0; n <= 12; n++ {
		for mask := 0; mask < 1<<n; mask++ {
			ids := make([]int, n)
			for i := range n {
				ids[i] = (mask >> i) & 1
			}
			for _, once := range []bool{false, true} {
				got := []float64{.2, .5, .3}
				want := slices.Clone(got)
				for id := range want {
					seq := append(slices.Clone(ids), id)
					times, length := 0, 0
					for l := 4; l <= 7 && l < len(seq); l++ {
						for i := 0; i+l < len(seq); i++ {
							if slices.Equal(seq[i:i+l], seq[len(seq)-l:]) {
								if l == 4 {
									times++
								}
								length = l
							}
						}
					}
					if length == 7 || once && times >= 2 {
						want[id] /= []float64{2, 4, 16, 256}[length-4]
					}
				}
				rpAdjust(got, ids, once)
				total := want[0] + want[1] + want[2]
				for j := range want {
					d := got[j] - want[j]/total
					if d > 1e-14 || d < -1e-14 {
						t.Fatalf("mismatch %v %v %v", ids, once, got)
					}
				}
			}
		}
	}
	if rpThird([]rune("ああああああ")) != 1 || rpThird([]rune("掲示板。掲示板。")) != 0 {
		t.Fatal("counts")
	}
	x := make([]ncTrend, 18)
	x[0].mean, x[2].mean, x[4].mean, x[6].mean, x[7].mean = 5, 3, 10, .01, -.25
	if !rpGuard(x) {
		t.Fatal("boundary")
	}
	x[2].mean = 3.01
	if rpGuard(x) {
		t.Fatal("limit")
	}
}
