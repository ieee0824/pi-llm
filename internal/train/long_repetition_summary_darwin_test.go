//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"os"
	"testing"
)

type lrCount struct {
	n                                             int
	parts                                         [4]rsText
	onset                                         [4]int
	capped, persisted, returned, different, ended int
}

func (z *lrCount) add(r lrRow) {
	z.n++
	for j, x := range r.Parts {
		z.parts[j].Event += x.Event
		z.parts[j].Dup4 += x.Dup4
		z.parts[j].Trained3 += x.Trained3
		z.parts[j].Distinct += x.Distinct
	}
	when := r.First.Finish
	z.capped += when
	switch {
	case when == 0:
		z.onset[3]++
		z.capped += 128
	case when <= 48:
		z.onset[0]++
	case when <= 80:
		z.onset[1]++
	default:
		z.onset[2]++
	}
	switch r.Fate {
	case "persisted":
		z.persisted++
	case "returned":
		z.returned++
	case "different":
		z.different++
	case "ended":
		z.ended++
	case "none":
	default:
		panic("fate")
	}
}

var lrSlices = []string{"first", "middle", "last", "full"}

func (z lrCount) tabulate(t *testing.T, b pgTables, name, source string) map[string]float64 {
	rates := map[string]float64{}
	for j, iv := range lrIntervals {
		n, h, r := z.n, iv[1]-iv[0], z.parts[j]
		x := []float64{pgPct(r.Event, n), pgPct(r.Dup4, (h-3)*n), float64(r.Distinct) / float64(n), pgPct(r.Trained3, (h-2)*n)}
		for k, label := range []string{"events_pct", "dup4_pct", "distinct", "seen3_pct"} {
			rates[lrSlices[j]+"_"+label] = x[k]
		}
		b.line("windows", "%s,%s,%s,%d,%d,%d,%d,%d,%s", name, source, lrSlices[j], iv[0]+1, iv[1], n, r.Event, r.Dup4, ulFloats(x))
	}
	if z.n != z.onset[0]+z.onset[1]+z.onset[2]+z.onset[3] || z.parts[3].Event+z.onset[3] != z.n || z.persisted+z.returned+z.different+z.ended != z.parts[3].Event || z.parts[0].Event != z.onset[0] {
		t.Fatal("totals")
	}
	terminal := z.persisted + z.returned + z.different
	rates["capped_chars"] = float64(z.capped) / float64(z.n)
	rates["terminal_pct"] = pgPct(terminal, z.n)
	rates["persisted_pct"] = pgPct(z.persisted, z.n)
	b.line("events", "%s,%s,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%.8f", name, source, z.n, z.onset[0], z.onset[1], z.onset[2], z.onset[3], z.persisted, z.returned, z.different, z.ended, terminal, rates["capped_chars"])
	return rates
}
func lrDecision(early, last float64, earlyDown, down, up int) string {
	switch {
	case last <= -10 && down >= 2:
		return "support"
	case last >= 10 && up >= 2:
		return "against"
	case early <= -10 && earlyDown >= 2 && last > -5 && last < 5:
		return "delay_compatible"
	default:
		return "undecided"
	}
}

func lrSummary(t *testing.T, dir, uldir string, seeds []int) pgTables {
	b := pgTables{}
	b.line("windows", "model,source,window,from,to,n,events,dup4,events_pct,dup4_pct,mean_distinct,seen3_pct")
	b.line("events", "model,source,n,by48,by49to80,by81to128,none,persisted,returned,different,ended,terminal,capped_mean")
	b.line("overview", "arm,metric,seeds,mean,sd")
	b.line("paired", "arm,vs,seed,window,resolved,new,both,neither,first_resolved,first_new,delta_events_pp")
	b.line("diff", "arm,vs,metric,seeds,mean,sd,down,up")
	b.line("decision", "arm,vs,seeds,first_pp,first_down,last_pp,last_down,last_up,verdict")
	values := map[string]map[string]float64{}
	var reference lrRun
	for _, s := range seeds {
		var plain lrRun
		for _, a := range ulArms {
			name := pgName(a, s)
			z := lrGet(t, dir, name)
			m := ulLoadRun(t, uldir, pgName("Plain", s))
			w := m.Original
			if a != "Base" {
				p := ulLoadRun(t, uldir, name)
				if p.Original != m.Original {
					t.Fatal("origin")
				}
				w = p.Weight
			}
			if z.Weight != w {
				t.Fatal("source weight", name)
			}
			if reference.Name == "" {
				reference = z
			}
			if reference.Trigrams != z.Trigrams {
				t.Fatal("dictionary")
			}
			if a == "Plain" {
				plain = z
			}
			var agg [3]lrCount
			for i, x := range z.Rows {
				if reference.Rows[i].Prompt != x.Prompt {
					t.Fatal("pair", i)
				}
				agg[i/128].add(x)
				agg[2].add(x)
			}
			for j, k := range []string{"Wiki", "Book", "both"} {
				v := agg[j].tabulate(t, b, name, k)
				if j == 2 {
					values[name] = v
				}
			}
			if a == "Fixed" || a == "Refresh" {
				for j, window := range lrSlices {
					fixed, induced, both, neither, first, back := 0, 0, 0, 0, -1, -1
					for k, x := range z.Rows {
						l, r := plain.Rows[k].Parts[j].Event, x.Parts[j].Event
						switch {
						case l > r:
							fixed++
							if first < 0 {
								first = k
							}
						case l < r:
							induced++
							if back < 0 {
								back = k
							}
						case l == 1:
							both++
						default:
							neither++
						}
					}
					b.line("paired", "%s,Plain,%d,%s,%d,%d,%d,%d,%d,%d,%.8f", a, s, window, fixed, induced, both, neither, first, back, pgPct(induced-fixed, 256))
				}
			}
		}
	}
	metrics := []string{"terminal_pct", "persisted_pct", "capped_chars"}
	for _, p := range lrSlices {
		for _, k := range []string{"events_pct", "dup4_pct", "distinct", "seen3_pct"} {
			metrics = append(metrics, p+"_"+k)
		}
	}
	for _, arm := range ulArms {
		means := map[string]float64{}
		downs, ups := map[string]int{}, map[string]int{}
		for _, k := range metrics {
			var xs, ds []float64
			for _, s := range seeds {
				x, ok := values[pgName(arm, s)][k]
				if !ok || !finite(x) {
					t.Fatal("measure", k)
				}
				xs = append(xs, x)
				d := x - values[pgName("Plain", s)][k]
				ds = append(ds, d)
				downs[k] += qBool(d < 0)
				ups[k] += qBool(d > 0)
			}
			m, sd := pgMeanSD(xs)
			b.line("overview", "%s,%s,%d,%.8f,%.8f", arm, k, len(seeds), m, sd)
			if arm == "Plain" {
				continue
			}
			m, sd = pgMeanSD(ds)
			means[k] = m
			b.line("diff", "%s,Plain,%s,%d,%.8f,%.8f,%d,%d", arm, k, len(seeds), m, sd, downs[k], ups[k])
		}
		if arm == "Fixed" || arm == "Refresh" {
			start, end := "first_events_pct", "last_events_pct"
			rule := "reference"
			if arm == "Fixed" && len(seeds) == 3 {
				rule = lrDecision(means[start], means[end], downs[start], downs[end], ups[end])
			}
			b.line("decision", "%s,Plain,%d,%.8f,%d,%.8f,%d,%d,%s", arm, len(seeds), means[start], downs[start], means[end], downs[end], ups[end], rule)
		}
	}
	crCheckTables(t, b)
	return b
}
func TestLongRepetitionSummary(t *testing.T) {
	key := os.Getenv("LONG_REP_SUMMARY")
	if key == "" {
		t.Skip("LONG_REP_SUMMARY=all or archive")
	}
	t.Chdir("../..")
	seeds, path, base := pgSeeds, lrRoot, ulRoot
	if key == "archive" {
		path = lrArchive + "runs/"
		base = path
	} else if key != "all" {
		seeds = ulSeed(key)
	}
	b := lrSummary(t, path, base, seeds)
	if key == "archive" {
		for k, w := range b {
			a, e := os.ReadFile(lrArchive + k + ".csv")
			mustWiki(e)
			if string(a) != w.String() {
				t.Fatal("archive mismatch", k)
			}
		}
	} else {
		b.save(lrRoot + "tables/")
	}
	fmt.Print(b["decision"].String())
}
func TestLongRepetitionRules(t *testing.T) {
	if lrDecision(-22, -10, 3, 2, 1) != "support" || lrDecision(-13, 10, 2, 0, 3) != "against" || lrDecision(-11, -5, 3, 3, 0) != "undecided" || lrDecision(-10, 4.99, 2, 1, 2) != "delay_compatible" || lrDecision(-2, 2, 0, 1, 2) != "undecided" {
		t.Fatal("rules")
	}
	var example lrCount
	tri := rsTri{}
	example.add(lrInspect(tri, "あいうえおかきくけこさしすせそた", fmt.Sprintf("%0128d", 0)))
	b := pgTables{}
	m := example.tabulate(t, b, "example", "both")
	if m["last_events_pct"] != 100 || m["full_distinct"] != 1 || m["capped_chars"] != 6 || m["persisted_pct"] != 100 {
		t.Fatal(m)
	}
}
