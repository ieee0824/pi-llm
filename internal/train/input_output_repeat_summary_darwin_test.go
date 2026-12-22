//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

var frMetrics = []string{"repeat12", "near12", "cycle", "tail", "dup4", "prompt4", "bpc", "accuracy", "first32", "prompt2", "kanji2", "self4"}
var frPairs = [][2]int{{3, 1}, {3, 2}, {3, 4}, {3, 0}, {2, 0}, {1, 0}, {4, 0}}

func frTotal(t *testing.T, b pgTables, v frResult, k, source int) []float64 {
	mode := frModes[k]
	doc := []string{"Wiki", "Book", "all"}[source]
	rows := v.Rows
	if source < 2 {
		rows = rows[source*frN : (source+1)*frN]
	}
	r, near, cy, tail, dup, shared, n := 0, 0, 0, 0, 0, 0, len(rows)
	for _, x := range rows {
		g := x.Out[k]
		if len(g.Hash) != 64 || g.Near < qBool(g.Longest >= 12) || g.Dup4 > frBody-3 || g.Prompt4 > frBody-3 || g.Longest > frBody/2 || g.Tail > g.Cycle {
			t.Fatal("generation", v.Name, k)
		}
		r += qBool(g.Longest >= 12)
		near += g.Near
		cy += g.Cycle
		tail += g.Tail
		dup += g.Dup4
		shared += g.Prompt4
	}
	f := []float64{pgPct(r, n), pgPct(near, n), pgPct(cy, n), pgPct(tail, n), pgPct(dup, n*(frBody-3)), pgPct(shared, n*(frBody-3))}
	b.line("generation", "%s,%s,%s,%d,%d,%d,%d,%d,%d,%d,%d,%.8f,%.8f,%.8f,%.8f,%.8f,%.8f", v.Name, mode, doc, n, r, near, cy, tail, dup, shared, n*(frBody-3), f[0], f[1], f[2], f[3], f[4], f[5])
	if k >= 4 {
		return f
	}
	for j, part := range frParts {
		labels, hits, bits := 0, 0, 0.
		for _, x := range rows {
			z := x.Teacher[j]
			if j == 0 && z.N != frBody || j == 1 && z.N != 32 || z.N > frBody || z.Hits[k] > z.N || z.Hits[k] < 0 || z.Bits[k] < 0 {
				t.Fatal("labels", v.Name, k, j)
			}
			labels += z.N
			hits += z.Hits[k]
			bits += z.Bits[k]
		}
		if labels == 0 {
			t.Fatal("empty subgroup", doc, part)
		}
		bpc, acc := bits/float64(labels), pgPct(hits, labels)
		b.line("prediction", "%s,%s,%s,%s,%d,%d,%.9f,%.9f,%.8f", v.Name, mode, doc, part, labels, hits, bits, bpc, acc)
		f = append(f, bpc)
		if j == 0 {
			f = append(f, acc)
		}
	}
	return f
}

func frDecision(v ncTrend, n int, delta float64) string {
	if n != 3 {
		return "pending"
	}
	if v.mean <= -delta && v.down >= 2 {
		return "support"
	}
	if v.mean >= delta && v.up >= 2 {
		return "against"
	}
	return "unclear"
}
func frGuard(repeat, reuse string, c, d ncTrend, loss, acc, old float64) bool {
	return repeat == "support" && reuse == "support" && c.mean <= -10 && d.mean <= -10 && c.down >= 2 && d.down >= 2 && loss <= .05 && acc >= -.5 && old <= 5
}
func frTables(t *testing.T, root string, seeds []int, bases []string) pgTables {
	b := pgTables{}
	b.line("generation", "model,mode,source,n,repeat12,near12,cycles,tails,dup4,prompt4,windows4,repeat12_pct,near12_pct,cycle_pct,tail_pct,dup4_pct,prompt4_pct")
	b.line("prediction", "model,mode,source,part,n,hits,bits,bpc,accuracy_pct")
	b.line("paired", "model,mode,vs,both,resolved,induced,neither,first_resolved,first_induced")
	b.line("overview", "base,mode,metric,trials,mean,sd")
	b.line("contrasts", "base,mode,vs,metric,trials,mean,sd,up,down")
	b.line("decision", "base,trials,repeat,reuse,eligible,repeat_vs_key_pp,cycle_vs_key_pp,dup4_vs_key_pp,bpc_vs_key,acc_vs_key_pp,repeat_vs_old_pp,prompt2_bpc_vs_soft")
	var ref []frSample
	for _, base := range bases {
		if !slices.Contains(frBases, base) {
			t.Fatal("base")
		}
		var stats [6][12][]float64
		n := len(seeds)
		for _, seed := range seeds {
			var v frResult
			name := pgName(base, seed)
			pgJSON(root+name+"-eval.json", &v)
			if v.Name != name || v.Manifest != frInput || len(v.Weight) != 64 || len(v.Rows) != 2*frN {
				t.Fatal("wrong summary input", name)
			}
			if ref == nil {
				ref = v.Rows
			}
			for i, g := range v.Rows {
				if g.Digest != ref[i].Digest || g.Out[5] != ref[i].Out[5] || len(g.Digest) != 64 {
					t.Fatal("different gold", i)
				}
				for j, p := range g.Teacher {
					if p.N != ref[i].Teacher[j].N {
						t.Fatal("different subgroup", i, j)
					}
				}
			}
			for k := range frModes {
				for doc := range 3 {
					r := frTotal(t, b, v, k, doc)
					if doc == 2 {
						for j, x := range r {
							stats[k][j] = append(stats[k][j], x)
						}
					}
				}
			}
			for _, pair := range frPairs {
				a, d := pair[0], pair[1]
				var counts [4]int
				first := [4]int{-1, -1, -1, -1}
				for i, r := range v.Rows {
					id := qBool(r.Out[a].Longest < 12) + 2*qBool(r.Out[d].Longest < 12)
					counts[id]++
					if first[id] < 0 {
						first[id] = i
					}
				}
				b.line("paired", "%s,%s,%s,%d,%d,%d,%d,%d,%d", name, frModes[a], frModes[d], counts[0], counts[1], counts[2], counts[3], first[1], first[2])
			}
		}
		for k, mode := range frModes {
			for j, metric := range frMetrics {
				if len(stats[k][j]) == 0 {
					continue
				}
				m, sd := pgMeanSD(stats[k][j])
				b.line("overview", "%s,%s,%s,%d,%.9f,%.9f", base, mode, metric, n, m, sd)
			}
		}
		var main [5][12]ncTrend
		for _, pair := range frPairs {
			k, l := pair[0], pair[1]
			for j, metric := range frMetrics {
				if len(stats[k][j]) == 0 || len(stats[l][j]) == 0 {
					continue
				}
				z := ncTrendOf(stats[k][j], stats[l][j])
				if k == 3 {
					main[l][j] = z
				}
				b.line("contrasts", "%s,%s,%s,%s,%d,%.9f,%.9f,%d,%d", base, frModes[k], frModes[l], metric, n, z.mean, z.sd, z.up, z.down)
			}
		}
		key, old, reuse := main[1], main[4][0].mean, main[2][9]
		repeat, words := frDecision(key[0], n, 20), frDecision(reuse, n, .05)
		ok := frGuard(repeat, words, key[2], key[4], key[6].mean, key[7].mean, old)
		b.line("decision", "%s,%d,%s,%s,%t,%.8f,%.8f,%.8f,%.9f,%.8f,%.8f,%.9f", base, n, repeat, words, ok, key[0].mean, key[2].mean, key[4].mean, key[6].mean, key[7].mean, old, reuse.mean)
	}
	return b
}
func TestOutputRepeatSummary(t *testing.T) {
	k := os.Getenv("FR_SUMMARY")
	if k == "" {
		t.Skip("FR_SUMMARY=all")
	}
	t.Chdir("../..")
	seeds, bases, root := pgSeeds, frBases, frRoot
	if k == "archive" {
		root = frArchive + "runs/"
	} else if k != "all" {
		seeds = ulSeed(k)
	}
	if v := os.Getenv("FR_BASE"); v != "" {
		bases = strings.Split(v, ",")
	}
	b := frTables(t, root, seeds, bases)
	if k == "archive" {
		for key, v := range b {
			data, e := os.ReadFile(frArchive + key + ".csv")
			if e != nil || string(data) != v.String() {
				t.Fatal("archive", key, e)
			}
		}
	} else {
		b.save(frRoot + "tables/")
	}
	fmt.Print(b["decision"].String())
}

func TestOutputRepeatRules(t *testing.T) {
	a := ncTrendOf([]float64{-31, -31, 2}, nil)
	b := ncTrendOf([]float64{21, 21, 18}, nil)
	z := ncTrendOf([]float64{-90, 2, 1}, nil)
	s := ncTrendOf([]float64{-.1, -.1, 0}, nil)
	if frDecision(a, 3, 20) != "support" || frDecision(b, 3, 20) != "against" || frDecision(z, 3, 20) != "unclear" || frDecision(s, 3, .05) != "support" || frDecision(a, 2, 20) != "pending" {
		t.Fatal("directions")
	}
	if !frGuard("support", "support", a, a, .05, -.5, 5) || frGuard("support", "support", a, z, 0, 0, 0) || frGuard("support", "support", a, a, 0, 0, 5.01) {
		t.Fatal("guard")
	}
}
