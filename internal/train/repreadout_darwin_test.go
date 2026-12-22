//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// This optional diagnostic reloads only the rows flagged by pgScore.
// Neither the original logits nor the primary CPU scores are replaced.
func TestRepReadoutParity(t *testing.T) {
	mode := os.Getenv("PG_READOUT")
	if mode == "" {
		t.Skip("PG_READOUT=partial or all")
	}
	t.Chdir("../..")
	paths, err := filepath.Glob(pgRoot + "*-final.json")
	mustWiki(err)
	if (mode == "all" && len(paths) != 42) || len(paths) == 0 {
		t.Fatal("scored models", len(paths))
	}
	g := loopDevice(t)
	var table strings.Builder
	w := csv.NewWriter(&table)
	mustWiki(w.Write(strings.Split("model,split,source,index,position,target_id,cpu_top,metal_top,cpu_logit_gap,metal_logit_gap,cpu_a_minus_b,metal_a_minus_b,max_abs_logit_error,cpu_bits,metal_bits", ",")))
	cases, labels, n := 0, 0, 0
	for _, path := range paths {
		key := strings.TrimSuffix(filepath.Base(path), "-final.json")
		var report pgResult
		pgJSON(path, &report)
		if report.Name != key {
			t.Fatal("identity")
		}
		labels += report.Parity.N
		if report.Parity.Classification == 0 && report.Parity.Large == 0 {
			continue
		}
		name, held := strings.CutSuffix(key, "-reserve")
		split := "test"
		if held {
			split = "reserve"
		}
		m, c, r := pgChecked(t, name)
		if r.WeightHash != report.ModelSHA {
			t.Fatal("weights")
		}
		rows := pgRead(t, c, split)
		flags := pgCSV(t, pgRoot+key+"-flags.csv", 7)
		changes := 0
		for _, f := range flags {
			k, i, j := slices.Index(pgDocs, f[0]), qInt(f[1]), qInt(f[2])-1
			x := rows[k][i]
			d := decoder(m, c)
			var cpu []float32
			for _, v := range x[:j+1] {
				cpu = namesLogits(d, v)
			}
			_, e := g.pixelBatch(m, c, rows[k][i/8*8:i/8*8+8], false)
			mustWiki(e)
			op := g.forward[g.inferenceEnd-1]
			row := i%8*pgLength + j
			offset := int(op.args[1]) + row*len(cpu)
			gpu := g.mem[offset : offset+len(cpu)]
			gold := x[j+1][0]
			a, b := namesTop(cpu), namesTop(gpu)
			ce := namesLoss(cpu, gold)
			ge := float64(g.mem[g.losses+row]) / math.Ln2
			if qBool(a == gold) != qInt(f[3]) || qBool(b == gold) != qInt(f[4]) || math.Abs(ce-qFloat(f[5])) > 1e-8 || math.Abs(ge-qFloat(f[6])) > 1e-8 {
				t.Fatal("flag not reproduced", key, i, j)
			}
			changes += qBool((a == gold) != (b == gold))
			maxErr := 0.
			for id, z := range cpu {
				maxErr = max(maxErr, math.Abs(float64(z)-float64(gpu[id])))
			}
			margin := func(v []float32, id int) float64 {
				gap := math.Inf(1)
				for j, x := range v {
					if id != j {
						gap = min(gap, float64(v[id])-float64(x))
					}
				}
				return gap
			}
			line := fmt.Sprintf("%s,%s,%s,%d,%d,%d,%d,%d,%.12g,%.12g,%.12g,%.12g,%.12g,%.10f,%.10f", name, split, f[0], i, j+1, gold, a, b, margin(cpu, a), margin(gpu, b), float64(cpu[a])-float64(cpu[b]), float64(gpu[a])-float64(gpu[b]), maxErr, ce, ge)
			fmt.Println(line)
			mustWiki(w.Write(strings.Split(line, ",")))
			cases++
		}
		if changes != report.Parity.Classification {
			t.Fatal("classification count")
		}
		n += changes
	}
	w.Flush()
	mustWiki(w.Error())
	fmt.Printf("split/model evaluations=%d positions=%d flagged=%d disagreements=%d\n", len(paths), labels, cases, n)
	mustWiki(os.WriteFile(pgRoot+"readout-"+mode+".csv", []byte(table.String()), 0644))
}
