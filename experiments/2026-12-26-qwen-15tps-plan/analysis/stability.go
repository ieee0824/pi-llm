//go:build ignore

package main

import (
	"fmt"
	"github.com/ieee0824/pi-llm/internal/qwen"
	"path/filepath"
	"slices"
)

type variation struct {
	min, max           int
	medianSec, spanPct float64
	pairs, small, full int
}

func variationOf(times []int) variation {
	check(len(times) >= 2, "not enough controls")
	s := slices.Sorted(slices.Values(times))
	x := variation{min: s[0], max: s[len(s)-1], medianSec: medianUs(s)}
	check(x.min > 0, "invalid time")
	x.spanPct = float64(x.max-x.min) / (1e4 * x.medianSec)
	for i, slow := range s {
		for _, fast := range s[:i] {
			x.pairs++
			if (slow-fast)*500 > slow {
				x.small++
			}
			if (slow-fast)*100 > slow {
				x.full++
			}
		}
	}
	return x
}

// A change in pass order does not make a new question. Compare complete
// runs of the same image on identical input and verified decisions.
func stability(dirs []string, tok *qwen.Tokenizer) {
	refs := map[int]sample{}
	seen := map[string]bool{}
	var times, first []int
	fmt.Println("block\tpass\tsteps\tdecode_s\ttok_s\tfirst_mean_s\tpeak_C")
	for _, dir := range dirs {
		key := filepath.Base(dir)
		check(!seen[key], "duplicate control %s", key)
		seen[key] = true
		data := loadBlock(dir, tok)
		rows := selectRows(data, "old", "D", 0, 0)
		check(len(rows) == 4 && rows[0].stage == "dev", "not the same development control: %s", dir)
		for _, r := range rows {
			if base, ok := refs[r.q]; ok {
				requireSame(base.answer, r.answer, dir)
				check(r.s["verified"] == base.s["verified"] && r.s["proposed"] == base.s["proposed"], "control routing: %s", dir)
			} else {
				refs[r.q] = r
			}
		}
		g := summarize(rows)
		check(g.steps() == 839 && g.s["verified"] == 223 && g.s["proposed"] == 320, "control mismatch: %s", dir)
		times = append(times, g.s["decode_us"])
		first = append(first, g.s["first_us"])
		fmt.Printf("%s\t%d\t%d\t%.6f\t%.6f\t%.6f\t%.3f\n", key, rows[0].pass, g.steps(), 1e-6*float64(g.s["decode_us"]), g.rate(), g.meanFirst(), float64(g.peak)/1000)
	}
	fmt.Println("# metric\tblocks\tmin_s\tmedian_s\tmax_s\tspan_pct\tpairs\tover_0.2pct\tover_1pct")
	for i, v := range [][]int{times, first} {
		x := variationOf(v)
		fmt.Printf("# %s\t%d\t%.6f\t%.6f\t%.6f\t%.5f\t%d\t%d\t%d\n", []string{"decode", "first_sum"}[i], len(v), float64(x.min)*1e-6, x.medianSec, float64(x.max)*1e-6, x.spanPct, x.pairs, x.small, x.full)
	}
}
