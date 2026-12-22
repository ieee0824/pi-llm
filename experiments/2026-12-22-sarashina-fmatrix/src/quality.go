//go:build sarafm

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"
)

type metric struct {
	n, correct, same int
	nll              float64
}

func (m *metric) add(loss float64, hit, agree bool) {
	m.n++
	m.nll += loss
	if hit {
		m.correct++
	}
	if agree {
		m.same++
	}
}
func (m metric) loss() float64 { return m.nll / float64(m.n) }
func (m metric) line(g, q int, base metric) string {
	return fmt.Sprintf("%s,%d,%d,%d,%d,%.9f,%.9f\n", suffix(g), q, m.n, m.correct, m.same, m.loss(), m.loss()-base.loss())
}
func score(row []float32, target int) (int, float64) {
	pick := 0
	for i, x := range row {
		if x > row[pick] {
			pick = i
		}
	}
	mx := float64(row[pick])
	sum := 0.0
	for _, v := range row {
		sum += math.Exp(float64(v) - mx)
	}
	loss := math.Log(sum) + mx - float64(row[target])
	require(!math.IsNaN(loss) && !math.IsInf(loss, 0) && loss >= 0, "bad probability")
	return pick, loss
}
func evaluate(dir, file, dest string, groups []int) {
	check(os.MkdirAll(dest, 0755))
	v := tokenizer(filepath.Join(dir, "tokenizer.model"))
	d := prompts(file, v)
	enc, e := json.Marshal(d)
	check(e)
	check(os.WriteFile(filepath.Join(dest, "tokens.json"), append(enc, '\n'), 0644))
	fmt.Printf("%s questions=%d positions=%d targets=%d\n", dir, len(d.Begin)-1, len(d.Tokens), len(d.Targets))
	start := time.Now()
	var totals, detail bytes.Buffer
	fmt.Fprintln(&totals, "group,question,n,correct,agree_bf16,nll,delta_nll")
	fmt.Fprintln(&detail, "group,question,position,target,top1,nll")
	var base []metric
	reference := make([]int, len(d.Targets))
	for _, g := range groups {
		w := openWeights(dir, g)
		logits := w.predict(d)
		check(w.file.Close())
		stats := make([]metric, len(d.Begin))
		for j, target := range d.Targets {
			pred, nll := score(logits[j*w.V:(j+1)*w.V], target)
			if g == 0 {
				reference[j] = pred
			}
			q := d.Question[j]
			stats[q].add(nll, target == pred, pred == reference[j])
			stats[0].add(nll, target == pred, pred == reference[j])
			fmt.Fprintf(&detail, "%s,%d,%d,%d,%d,%.9f\n", suffix(g), q, d.Positions[j]-d.Begin[q-1], target, pred, nll)
		}
		if g == 0 {
			base = stats
		}
		for i, s := range stats {
			totals.WriteString(s.line(g, i, base[i]))
		}
		fmt.Printf("%s +%.1fs %s", dir, time.Since(start).Seconds(), stats[0].line(g, 0, base[0]))
	}
	check(os.WriteFile(filepath.Join(dest, "quality.csv"), totals.Bytes(), 0644))
	check(os.WriteFile(filepath.Join(dest, "positions.csv"), detail.Bytes(), 0644))
}
