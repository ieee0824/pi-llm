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

func soOdds(p float64) float64 {
	if !(p > 0 && p < 1) {
		panic("probability")
	}
	return math.Log2(p) - math.Log2(1-p)
}
func soDecision(diff, zero, one, two float64, down, up int) (string, bool) {
	if diff <= -.25 && down >= 2 {
		return "support", two < 0 && math.Abs(zero) < .1 && math.Abs(one) < .1
	}
	if diff >= .25 && up >= 2 {
		return "against", false
	}
	return "undecided", false
}

var soMeasures = []string{"odds_zero", "odds_one", "odds_two", "odds_control", "two_minus_control", "two_minus_one", "p_zero_pct", "p_one_pct", "p_two_pct", "p_control_pct", "top_zero_pct", "top_one_pct", "top_two_pct", "top_control_pct", "first_phrase_bits", "train_top_pct", "train_p_pct", "train_correct_pct", "train_bpc"}

type soMark struct {
	n       int
	bits    float64
	top     [4]int
	p, odds [4]float64
}

func (s *soMark) add(v soForce) {
	s.n++
	s.bits += v.ForcedBits
	for k, p := range []float64{v.P[0], v.P[1], v.P[2], v.OtherP} {
		s.p[k] += p
		s.odds[k] += soOdds(p)
		if k < 3 {
			s.top[k] += v.Top[k]
		} else {
			s.top[k] += v.OtherTop
		}
	}
}
func (s soMark) rates() []float64 {
	v := []float64{}
	n := float64(s.n)
	for _, o := range s.odds {
		v = append(v, o/n)
	}
	v = append(v, v[2]-v[3], v[2]-v[1])
	for _, p := range s.p {
		v = append(v, 100*p/n)
	}
	for _, k := range s.top {
		v = append(v, pgPct(k, s.n))
	}
	return append(v, s.bits/n)
}
func soTabulate(t *testing.T, b pgTables, r soRun, k int) []float64 {
	word := phraseList[k]
	var marks [3]soMark
	for _, p := range r.Forced {
		for j, w := range p {
			marks[j].add(w[k])
			marks[2].add(w[k])
		}
	}
	for j, m := range marks {
		b.line("forced", "%s,%s,%s,%d,%d,%d,%d,%d,%s", r.Model, word, []string{"stop", "comma", "both"}[j], m.n, m.top[0], m.top[1], m.top[2], m.top[3], ulFloats(m.rates()))
	}
	out := marks[2].rates()
	for _, subset := range []string{"all", "so", "others"} {
		n, p, bits, correct, top, gold := 0, 0., 0., 0, 0, 0
		for _, a := range r.Cases {
			if a.Kind != k || subset == "so" && !a.GoldSo || subset == "others" && a.GoldSo {
				continue
			}
			n++
			bits += a.Bits
			p += a.Prob
			correct += qBool(a.Correct)
			top += qBool(a.TopSo)
			gold += qBool(a.GoldSo)
			if subset == "so" {
				b.line("rare", "%s,%s,%s,%d,%d,%t,%.8f,%.8f", r.Model, word, pgDocs[a.Doc], a.Row, a.Offset, a.TopSo, 100*a.Prob, a.Bits)
			}
		}
		v := []float64{pgPct(top, n), p * 100 / float64(n), pgPct(correct, n), bits / float64(n)}
		b.line("teacher", "%s,%s,%s,%d,%d,%d,%d,%s", r.Model, word, subset, n, gold, top, correct, ulFloats(v))
		if subset == "all" {
			out = append(out, v...)
		}
	}
	if len(out) != len(soMeasures) || slices.ContainsFunc(out, func(x float64) bool { return !finite(x) }) {
		t.Fatal("measures")
	}
	return out
}
func soSummary(t *testing.T, dir, uldir, olddir string, seeds []int) pgTables {
	b := pgTables{}
	b.line("forced", "model,word,separator,n,top_zero,top_one,top_two,top_control,%s", strings.Join(soMeasures[:15], ","))
	b.line("teacher", "model,word,subset,n,gold_so,top_so,correct,%s", strings.Join(soMeasures[15:], ","))
	b.line("rare", "model,word,doc,row,offset,top_so,p_so_pct,gold_bits")
	b.line("overview", "arm,word,measure,trials,mean,sd")
	b.line("paired", "arm,vs,word,measure,trials,mean,sd,down,up")
	b.line("decision", "arm,vs,word,trials,two_minus_control,sd,down,up,zero,one,two,control,verdict,selective")
	b.line("change", "arm,vs,word,seed,zero,one,two,control,two_minus_control")
	values := map[string][2][]float64{}
	for _, s := range seeds {
		old := pgCSV(t, olddir+pgName("Target", s)+"-contexts.csv", 10)
		for _, arm := range ulArms {
			name := pgName(arm, s)
			r := soRead(t, dir, name)
			plain := ulLoadRun(t, uldir, pgName("Plain", s))
			w := plain.Original
			if arm != "Base" {
				p := ulLoadRun(t, uldir, name)
				if p.Original != plain.Original {
					t.Fatal("origin")
				}
				w = p.Weight
			}
			if w != r.Weight {
				t.Fatal(name)
			}
			soValidate(t, r, old, arm == "Base")
			values[name] = [2][]float64{soTabulate(t, b, r, 0), soTabulate(t, b, r, 1)}
		}
	}
	for _, arm := range ulArms {
		for k, word := range phraseList[:2] {
			var effect []float64
			for _, s := range seeds {
				a, ref := values[pgName(arm, s)][k], values[pgName("Plain", s)][k]
				if arm != "Plain" {
					b.line("change", "%s,Plain,%s,%d,%.8f,%.8f,%.8f,%.8f,%.8f", arm, word, s, a[0]-ref[0], a[1]-ref[1], a[2]-ref[2], a[3]-ref[3], a[4]-ref[4])
				}
			}
			for i, l := range soMeasures {
				var xs, ds []float64
				down, up := 0, 0
				for _, s := range seeds {
					x := values[pgName(arm, s)][k][i]
					d := x - values[pgName("Plain", s)][k][i]
					xs = append(xs, x)
					ds = append(ds, d)
					down += qBool(d < 0)
					up += qBool(d > 0)
				}
				m, sd := pgMeanSD(xs)
				b.line("overview", "%s,%s,%s,%d,%.8f,%.8f", arm, word, l, len(seeds), m, sd)
				if arm == "Plain" {
					continue
				}
				m, sd = pgMeanSD(ds)
				effect = append(effect, m)
				b.line("paired", "%s,Plain,%s,%s,%d,%.8f,%.8f,%d,%d", arm, word, l, len(seeds), m, sd, down, up)
				if i == 4 && arm != "Base" {
					rule, local := "reference", false
					if k == 0 && arm == "Fixed" && len(seeds) == 3 {
						rule, local = soDecision(m, effect[0], effect[1], effect[2], down, up)
					}
					b.line("decision", "%s,Plain,%s,%d,%.8f,%.8f,%d,%d,%s,%s,%t", arm, word, len(seeds), m, sd, down, up, ulFloats(effect[:4]), rule, local)
				}
			}
		}
	}
	crCheckTables(t, b)
	return b
}
func TestRepContinueSummary(t *testing.T) {
	key := os.Getenv("SO_SUMMARY")
	if key == "" {
		t.Skip("SO_SUMMARY=all or archive")
	}
	t.Chdir("../..")
	path, uldir, old, seeds := soRoot, ulRoot, sbFolder, pgSeeds
	if key == "archive" {
		path = soArchive + "runs/"
		uldir = path
		old = path
	} else if key != "all" {
		seeds = ulSeed(key)
	}
	b := soSummary(t, path, uldir, old, seeds)
	if key == "archive" {
		for k, w := range b {
			x, e := os.ReadFile(soArchive + k + ".csv")
			mustWiki(e)
			if string(x) != w.String() {
				t.Fatal("archive", k)
			}
		}
	} else {
		b.save(soRoot + "tables/")
	}
	fmt.Print(b["decision"].String())
}
func TestRepContinueRules(t *testing.T) {
	if soOdds(.5) != 0 || soOdds(.25) >= -1 || math.Abs(soOdds(.2)+soOdds(.8)) > 1e-12 {
		t.Fatal("odds")
	}
	if s, ok := soDecision(-.25, .05, -.099, -.2, 2, 1); s != "support" || !ok {
		t.Fatal("support")
	}
	if s, ok := soDecision(-.25, .1, .05, -.2, 2, 1); s != "support" || ok {
		t.Fatal("selectivity")
	}
	if s, _ := soDecision(.25, 0, 0, 0, 1, 2); s != "against" {
		t.Fatal("direction")
	}
	if s, _ := soDecision(-.4, 0, 0, 0, 1, 2); s != "undecided" {
		t.Fatal("insufficient seeds")
	}
	if soSafe("あいうえおかきくけこさしすせそ。") || soSafe("その時、あいうえおかきくけこさし") || !soSafe("あいうえおかきくけこさしすせそた") {
		t.Fatal("text")
	}
}
