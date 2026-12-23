//go:build sarafm

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"fmt"
	"math"
	"slices"
	"strconv"
)

func kvCSV(name string, fields int) [][]string {
	r := csv.NewReader(bytes.NewReader(kvRead(kvRoot + "/" + name + ".csv")))
	r.FieldsPerRecord = fields
	rows, e := r.ReadAll()
	check(e)
	return rows[1:]
}
func kvFloat(s string) float64 {
	x, e := strconv.ParseFloat(s, 64)
	check(e)
	require(!math.IsNaN(x) && !math.IsInf(x, 0), "nonfinite number")
	return x
}
func kvCheckCal(data []kvText, rank []int) {
	rows := kvCSV("calibration", 5)
	require(len(rows) == kvCal*(1+kvLayers), "incomplete calibration")
	var sums, minD, maxD [kvLayers]float64
	var improved [kvLayers]int
	for i := range kvCal {
		base := kvFloat(rows[i*25][3])
		for l := -1; l < kvLayers; l++ {
			row := rows[i*25+l+1]
			require(row[0] == data[i].Book.ID && row[1] == strconv.Itoa(l) && row[2] == "512", "calibration key mismatch")
			v := kvFloat(row[4])
			require(math.Abs(kvFloat(row[3])-base-v) < 2e-11, "calibration score mismatch")
			if l == -1 {
				continue
			}
			sums[l] += v
			if i == 0 || v < minD[l] {
				minD[l] = v
			}
			if i == 0 || v > maxD[l] {
				maxD[l] = v
			}
			if v < 0 {
				improved[l]++
			}
		}
	}
	var out kvTable
	out.row("rank", "layer", "mean_delta_nll", "min_delta", "max_delta", "nll_wins", "works", "sel5", "sel8")
	for i, l := range rank {
		if i > 0 {
			prev := rank[i-1]
			require(sums[prev] < sums[l] || sums[prev] == sums[l] && prev < l, "calibration and selection disagree")
		}
		out.row(i+1, l, sums[l]/kvCal, minD[l], maxD[l], improved[l], kvCal, i < 5, i < 8)
	}
	out.file("sensitivity")
}
func kvCheckSplit(data []kvText) {
	split := kvCSV("split", 8)
	require(len(data) == len(split), "split size")
	for i, item := range data {
		r := split[i]
		require((i < kvCal) == (r[0] == "cal") && item.Book.ID == r[2] && r[7] == fmt.Sprintf("%x", sha256.Sum256(kvIDs(item.Tokens))), "different data at %d", i)
	}
}
func kvEffects(x [4][4]float64) (pos, zero int, total float64) {
	for i := range 4 {
		for j := i + 1; j < 4; j++ {
			d := (x[i][i] - x[i][j]) - (x[j][i] - x[j][j])
			if d > 0 {
				pos++
			} else if d == 0 {
				zero++
			}
			total += d
		}
	}
	return
}
func (c kvPrompt) report(t textModel, plans []kvPlan, summary *kvTable) {
	sets := c.sets(t)
	labels := kvLabels(t, c.labels)
	rows := kvCSV(c.key, 12)
	require(len(rows) == len(plans)*3*4, "incomplete probe")
	index := 0
	for _, p := range plans {
		sumChoice, sumFull, sumLoss := 0, 0, 0.
		sumPos, sumTie, sumEffect := 0, 0, 0.
		for _, off := range kvOffsets {
			correct, full, loss := 0, 0, 0.
			var matrix [4][4]float64
			var reset []string
			for j, ids := range sets[off] {
				row := rows[index]
				index++
				if p.Name == "reset1024" {
					ids = ids[1024:]
					if off < 1024 {
						if j > 0 {
							require(slices.Equal(row[7:12], reset), "information leaked into truncated context")
						}
						reset = row[7:12]
					}
				}
				require(row[0] == p.Name && iOf(row[1]) == off && iOf(row[2]) == j+1, "probe row alignment")
				require(row[11] == fmt.Sprintf("%x", sha256.Sum256(kvIDs(ids))), "probe input hash")
				x := make([]float32, 4)
				for k := range x {
					x[k] = float32(kvFloat(row[k+7]))
					matrix[j][k] = float64(x[k])
				}
				best, z := normalize(x)
				current := z - float64(x[j])
				require(best+1 == iOf(row[3]) && math.Abs(current-kvFloat(row[6])) < 1e-8, "probe score mismatch")
				yes := iOf(row[4]) == labels[j]
				require(row[5] == strconv.FormatBool(yes), "probe full mismatch")
				if yes {
					full++
				}
				if best == j {
					correct++
				}
				loss += current
			}
			pos, tie, effect := kvEffects(matrix)
			if p.Name == "reset1024" && off < 1024 {
				require(tie == 6, "lost record changed results")
			}
			summary.row(c.key, p.Name, off, 4, correct, full, loss/4, 6, pos, tie, effect/6)
			sumPos += pos
			sumTie += tie
			sumEffect += effect
			sumChoice += correct
			sumFull += full
			sumLoss += loss
		}
		summary.row(c.key, p.Name, "all", 12, sumChoice, sumFull, sumLoss/12, 18, sumPos, sumTie, sumEffect/18)
		fmt.Printf("%-10s four-choice=%d/12 full-vocab=%d/12 pairs=%d/18\n", p.Name, sumChoice, sumFull, sumPos)
	}
}
func kvCheckProbes(cloze bool) {
	t := newTextModel()
	cases, name := []kvPrompt{kvOriginal(t)}, "probe-summary"
	if cloze {
		cases, name = kvCloze(t), "cloze-summary"
	}
	var summary kvTable
	summary.row("prompt", "plan", "offset", "n", "choice_correct", "full_correct", "mean_choice_nll", "pairs", "positive", "tie", "mean_effect")
	for _, c := range cases {
		c.report(t, kvProbePlans(cloze), &summary)
	}
	summary.file(name)
}
func kvSanity(_ []string) {
	zeroHash(zeroModel, zeroSHA)
	checkZeroInputs()
	data := kvData()
	kvCheckSplit(data)
	rank := kvRank()
	plans := kvPlans(rank)
	kvCheckCal(data, rank)
	var meta kvTable
	ids := data[0].Tokens[:17]
	q := kvGuestRows("cal0-0016", kvPlanByName("k8v7"), ids, &meta)
	m := kvJSONRows("check/k8v7", ids[1:])
	fmt.Printf("Cal0 Cross-check: %d/%d top1 match\n", kvMeasure(m, q).same, len(q))
	for _, p := range plans {
		n := p.bytes() + 384
		fmt.Printf("%-8s ARM KV %d B %.6f MiB incl metadata, spare %+d B\n", p.Name, n, float64(n)/(1<<20), (60<<20)-n)
	}
}
func init() {
	actions["kv-probe-report"] = func(_ []string) { kvCheckProbes(false) }
	actions["kv-cloze-report"] = func(_ []string) { kvCheckProbes(true) }
	actions["kv-sanity"] = kvSanity
}
