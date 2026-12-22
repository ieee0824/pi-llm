//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

type ncGenTotals struct{ N, Events, Dup4, Copied int }

func ncTotal(b pgTables, v ncResult, mode int, doc int) []float64 {
	name := ncModes[mode]
	source := []string{"Wiki", "Book", "all"}[doc]
	first, last := doc*ncN, (doc+1)*ncN
	if doc == 2 {
		first, last = 0, 2*ncN
	}
	var metrics []float64
	for k, leg := range ncSplits {
		var sum ncLoss
		for j := first / ncN; j < last/ncN; j++ {
			sum.add(v.Stats[j][mode][k])
		}
		n := float64(sum.N)
		b.line("prediction", "%s,%s,%s,%s,%d,%d,%.9f,%.8f,%d,%d,%.8f,%.8f", v.Name, name, source, leg, sum.N, sum.Hits, sum.Bits/n, 100*float64(sum.Hits)/n, sum.Better, sum.Worse, sum.Gain, sum.Cost)
		if k == 0 {
			metrics = []float64{sum.Bits / n, 100 * float64(sum.Hits) / n}
		}
	}
	if mode >= 4 {
		return metrics
	}
	var totals ncGenTotals
	for _, x := range v.Rows[first:last] {
		z := x.Out[mode]
		totals.N++
		totals.Events += z.Event
		totals.Dup4 += z.Dup4
		totals.Copied += z.FromPrompt
	}
	n := float64(totals.N)
	metrics = append(metrics, 100*float64(totals.Events)/n, 100*float64(totals.Dup4)/(n*(ncGen-3)), 100*float64(totals.Copied)/(n*(ncGen-3)))
	b.line("generations", "%s,%s,%s,%d,%d,%d,%d,%.8f,%.8f,%.8f", v.Name, name, source, totals.N, totals.Events, totals.Dup4, totals.Copied, metrics[2], metrics[3], metrics[4])
	return metrics
}

type ncTrend struct {
	mean, sd float64
	up, down int
}

func ncTrendOf(x, y []float64) ncTrend {
	var diff []float64
	var res ncTrend
	for i, v := range x {
		d := v
		if y != nil {
			d -= y[i]
		}
		diff = append(diff, d)
		res.up += qBool(d > 0)
		res.down += qBool(d < 0)
	}
	res.mean, res.sd = pgMeanSD(diff)
	return res
}
func ncDecision(raw, count, feed ncTrend, n int) (string, string) {
	if n != 3 {
		return "pending", "pending"
	}
	score, feedback := "unclear", "unclear"
	if raw.mean <= -.01 && count.mean <= -.005 && raw.down >= 2 && count.down >= 2 {
		score = "support"
	} else if raw.mean >= .01 && count.mean >= .005 && raw.up >= 2 && count.up >= 2 {
		score = "against"
	}
	if feed.mean <= -5 && feed.down >= 2 {
		feedback = "support"
	} else if feed.mean >= 5 && feed.up >= 2 {
		feedback = "against"
	}
	return score, feedback
}
func ncGuard(score string, hits, events, dup float64) bool {
	return score == "support" && hits >= -.5 && events <= 2 && dup <= 2
}
func ncSummary(t *testing.T, root string, bases []string, seeds []int) pgTables {
	b := pgTables{}
	b.line("development", "model,lambda,scale,bpc,selected")
	b.line("prediction", "model,mode,source,subset,n,hits,bpc,accuracy_pct,better,worse,gain_bits,cost_bits")
	b.line("generations", "model,mode,source,rows,cycles,dup4,prompt4,cycles_pct,dup4_pct,prompt4_pct")
	b.line("paired", "model,mode,vs,both,resolved,induced,neither,first_resolved,first_induced")
	b.line("overview", "base,mode,metric,trials,mean,sd")
	b.line("contrasts", "base,mode,vs,metric,trials,mean,sd,down,up")
	b.line("decisions", "base,trials,primary,feedback,eligible,bpc_vs_raw,bpc_vs_count,cycles_vs_slide_pp,accuracy_vs_raw_pp,cycles_vs_raw_pp,dup4_vs_raw_pp")
	metrics := []string{"bpc", "accuracy_pct", "cycles_pct", "dup4_pct", "prompt4_pct"}
	matches := [][2]int{{1, 0}, {2, 0}, {3, 0}, {2, 1}, {2, 3}, {2, 4}, {2, 5}}
	var validation []ncRow
	for _, base := range bases {
		var all [6][5][]float64
		for _, seed := range seeds {
			v := ncRead(t, root, base, seed)
			if validation == nil {
				validation = v.Rows
			}
			for j, row := range v.Rows {
				if row.Digest != validation[j].Digest {
					t.Fatal("input differs", base, seed, j)
				}
			}
			for _, s := range v.Dev {
				b.line("development", "%s,%.2f,%.0f,%.9f,%t", v.Name, s.Mix.Lambda, s.Mix.Scale, s.Bits/(128*ncTail), s.Mix == v.Mix[1] || s.Mix == v.Mix[2])
			}
			for i := range ncModes {
				ncTotal(b, v, i, 0)
				ncTotal(b, v, i, 1)
				for k, val := range ncTotal(b, v, i, 2) {
					all[i][k] = append(all[i][k], val)
				}
			}
			for _, p := range matches {
				i, j := p[0], p[1]
				if j >= 4 {
					continue
				}
				var cells [4]int
				resolved, induced := -1, -1
				for n, row := range v.Rows {
					k := row.Out[i].Event*2 + row.Out[j].Event
					cells[k]++
					if k == 1 && resolved < 0 {
						resolved = n
					}
					if k == 2 && induced < 0 {
						induced = n
					}
				}
				b.line("paired", "%s,%s,%s,%d,%d,%d,%d,%d,%d", v.Name, ncModes[i], ncModes[j], cells[3], cells[1], cells[2], cells[0], resolved, induced)
			}
		}
		n := len(seeds)
		for i, mode := range ncModes {
			for k, metric := range metrics {
				if len(all[i][k]) == 0 {
					continue
				}
				a := ncTrendOf(all[i][k], nil)
				b.line("overview", "%s,%s,%s,%d,%.9f,%.9f", base, mode, metric, n, a.mean, a.sd)
			}
		}
		diff := func(i, j, k int) ncTrend { return ncTrendOf(all[i][k], all[j][k]) }
		for _, p := range matches {
			for k, metric := range metrics {
				i, j := p[0], p[1]
				if len(all[j][k]) == 0 {
					continue
				}
				a := diff(i, j, k)
				b.line("contrasts", "%s,%s,%s,%s,%d,%.9f,%.9f,%d,%d", base, ncModes[i], ncModes[j], metric, n, a.mean, a.sd, a.down, a.up)
			}
		}
		ra, co, feed := diff(2, 0, 0), diff(2, 1, 0), diff(2, 3, 2)
		hits, events, dup := diff(2, 0, 1).mean, diff(2, 0, 2).mean, diff(2, 0, 3).mean
		primary, feedback := ncDecision(ra, co, feed, n)
		eligible := base == "New" && ncGuard(primary, hits, events, dup)
		b.line("decisions", "%s,%d,%s,%s,%t,%.9f,%.9f,%.8f,%.8f,%.8f,%.8f", base, n, primary, feedback, eligible, ra.mean, co.mean, feed.mean, hits, events, dup)
	}
	return b
}
func TestPromptCacheSummary(t *testing.T) {
	key := os.Getenv("NC_SUMMARY")
	if key == "" {
		t.Skip("NC_SUMMARY=all")
	}
	t.Chdir("../..")
	seeds, root, bases := pgSeeds, ncRoot, ncBases
	if key == "archive" {
		root = ncArchive + "runs/"
	} else if key != "all" {
		seeds = ulSeed(key)
	}
	if s := os.Getenv("NC_BASE"); s != "" {
		if key == "archive" {
			t.Fatal("archive needs all arms")
		}
		bases = strings.Split(s, ",")
	}
	for _, k := range bases {
		if !slices.Contains(ncBases, k) {
			t.Fatal("base")
		}
	}
	b := ncSummary(t, root, bases, seeds)
	if key == "archive" {
		for s, tab := range b {
			data, e := os.ReadFile(ncArchive + s + ".csv")
			mustWiki(e)
			if string(data) != tab.String() {
				t.Fatal("archive", s)
			}
		}
	} else {
		b.save(ncRoot + "tables/")
	}
	fmt.Print(b["decisions"].String())
}
func TestPromptCacheRules(t *testing.T) {
	yes := ncTrendOf([]float64{-.02, -.02, .001}, nil)
	no := ncTrendOf([]float64{.02, .02, -.001}, nil)
	drop := ncTrendOf([]float64{-10, -6, 1}, nil)
	p, q := ncDecision(yes, yes, drop, 3)
	if p != "support" || q != "support" || !ncGuard(p, -.5, 2, 2) || ncGuard(p, -.501, 2, 2) || ncGuard(p, 0, 2.01, 0) || ncGuard(p, 0, 0, 2.01) {
		t.Fatal("boundary")
	}
	p, q = ncDecision(no, no, ncTrendOf([]float64{5, 5, 5}, nil), 3)
	if p != "against" || q != "against" || ncGuard(p, 1, -10, 0) {
		t.Fatal("direction")
	}
	p, q = ncDecision(yes, no, drop, 2)
	if p != "pending" || q != "pending" {
		t.Fatal("early")
	}
	if x, y := ncDecision(yes, no, yes, 3); x != "unclear" || y != "unclear" {
		t.Fatal("ties")
	}
}
