//go:build sarafm

package main

import (
	"bytes"
	"fmt"
	"math"
	"os"
)

type termAudit struct {
	seen      map[int]bool
	hit, miss obsCount
}

func newTermAudit(d dataset) *termAudit {
	a := &termAudit{seen: map[int]bool{}}
	for _, list := range [][]int{d.Tokens, d.Targets} {
		for _, k := range list {
			a.seen[k] = true
		}
	}
	return a
}
func (a *termAudit) add(id int, m obsCount) {
	if a.seen[id] {
		a.hit.add(m)
	} else {
		a.miss.add(m)
	}
}
func (a *termAudit) save(name string, total obsCount) {
	require(a.hit.n+a.miss.n == total.n && a.hit.correct+a.miss.correct == total.correct && math.Abs(a.hit.nll+a.miss.nll-total.nll) < 1e-6, "term total")
	check(os.MkdirAll(path("test", "terms"), 0755))
	text := "seen_in_calibration,targets,nll,kl,correct,agree\n" + a.hit.record(1) + a.miss.record(0)
	check(os.WriteFile(path("test", "terms", name+".csv"), []byte(text), 0644))
}
func robustness(names []string) {
	var q, t bytes.Buffer
	fmt.Fprintln(&q, "model,macro_nll,macro_improvement_vs_512,minimum_loo_gain,maximum_loo_gain")
	fmt.Fprintln(&t, "model,seen_in_calibration,targets,nll,kl,correct,agree,correct_pct,agree_pct")
	x := loadResults("test", "g512")
	var groupN [2]int
	for _, name := range names {
		y := loadResults("test", name)
		ma, mb, lo, hi := 0., 0., math.Inf(1), math.Inf(-1)
		for i, m := range x.per {
			n := y.per[i]
			ma += avg(m)
			mb += avg(n)
			change := (x.all.nll - m.nll - y.all.nll + n.nll) / float64(x.all.n-m.n)
			lo = min(lo, change)
			hi = max(hi, change)
		}
		fmt.Fprintf(&q, "%s,%.10f,%.10f,%.10f,%.10f\n", name, mb/float64(len(x.per)), (ma-mb)/float64(len(x.per)), lo, hi)
		rows := csvRows(path("test", "terms", name+".csv"))
		require(len(rows) == 2, "term groups")
		for _, r := range rows {
			n, flag := iOf(r[1]), iOf(r[0])
			if groupN[flag] == 0 {
				groupN[flag] = n
			}
			require(n == groupN[flag] && n > 0, "term split changed")
			fmt.Fprintf(&t, "%s,%s,%s,%s,%s,%s,%s,%.6f,%.6f\n", name, r[0], r[1], r[2], r[3], r[4], r[5], 100*fOf(r[4])/float64(n), 100*fOf(r[5])/float64(n))
		}
	}
	check(os.WriteFile(path("test", "macro.csv"), q.Bytes(), 0644))
	check(os.WriteFile(path("test", "terms.csv"), t.Bytes(), 0644))
}
func init() { actions["robustness"] = robustness }
