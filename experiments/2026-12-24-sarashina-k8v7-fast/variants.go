package main

import (
	"fmt"
	"path/filepath"
	"slices"
)

// Compare two case IDs inside each repetition. A faster implementation
// than the generic code can still be slower than the locked candidate.
func compareCases(g *block, reference, candidate int64, col string) ([]float64, []float64, []float64) {
	base, alt := g.data[reference], g.data[candidate]
	check(len(base) > 0 && len(alt) == len(base), "case %d or %d absent", reference, candidate)
	before, after, ratios := make([]float64, len(base)), make([]float64, len(base)), make([]float64, len(base))
	for i, x := range base {
		before[i] = float64(x.get(col)) / 1000
		after[i] = float64(alt[i].get(col)) / 1000
		check(before[i] > 0 && after[i] > 0 && alt[i].get("rep") == x.get("rep"), "bad pairing")
		ratios[i] = before[i] / after[i]
	}
	return before, after, ratios
}

func variantComparison(paths []string) {
	fmt.Println("Paired within image. Timed stages include row decoding. Input ids here are case numbers, not tokens.")
	fmt.Println("log width new reference candidate reps base_ms trial_ms min_x median_x max_x saved_pct qk_ms pv_ms")
	for _, path := range paths {
		t := readLayer(path)
		check(!t.virtual && len(t.groups) == 4 && len(t.groups[2].data) == 6, "expected six timed variants")
		label := filepath.Base(path)
		for _, g := range t.groups {
			base := int64(0)
			if g.kind == "KVREAD" && (t.groups[2].data[31] != nil || t.groups[2].data[39] != nil) {
				// D10 and D12 use mode 1 for the new four-column read.
				// Mode 2 is the locked implementation in the very same build.
				base = 2
			} else if g.kind == "KVFAST" {
				switch {
				case g.data[1] != nil: // D10, D11, D12
					base = 1
				case g.data[18] != nil: // D7, D8: fused at 1, tiled at 16
					base = 18
					if g.n == 16 {
						base = 6
					}
				}
			}
			for _, id := range g.order[:len(g.data)] {
				if id == base {
					continue
				}
				x, y, r := compareCases(g, base, id, "us")
				fmt.Printf("%s %d %d %d %d %d %.4f %.4f %s", label, g.width, g.n, base, id, len(r), median(x), median(y), describe(r))
				if g.kind == "KVFAST" {
					for _, col := range []string{"qk", "pv"} {
						_, v, _ := compareCases(g, base, id, col)
						fmt.Printf(" %.4f", median(v))
					}
				} else {
					fmt.Print(" - -")
				}
				fmt.Println()
			}
		}
	}
}

// Make sure results measured under different execution engines use
// identical inputs, implementation order and outputs, without pooling.
func checkPlatforms(emulated, physical string) {
	q, b := readLayer(emulated), readLayer(physical)
	check(!q.board && !q.virtual && b.board && q.image == b.image && len(q.groups) == len(b.groups), "mismatched platform or image")
	for i, g := range q.groups {
		p := b.groups[i]
		check(g.end == p.end && g.n == p.n && g.width == p.width && g.timed == p.timed && g.crc == p.crc && slices.Equal(g.order, p.order), "different shapes, order or output at %d", i)
	}
	fmt.Printf("%s %s image=%s groups=%d matched\n", filepath.Base(emulated), filepath.Base(physical), q.image, len(q.groups))
}
