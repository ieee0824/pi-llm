//go:build ignore

package main

import "fmt"

// For old, G, R, G+R, check both directions of the 8-question study.
// load already checks the trace, temperature, rotation and order within a block.
func comboNames(rows []sample) [4]string {
	const n = 2 * 8
	check(len(rows) == 8*n && len(groupNames(rows)) == 4, "need two passes of four builds")
	names := [4]string{"old", rows[n].variant, "price", rows[3*n].variant}
	check(names[3] == names[1]+"r", "inconsistent price variant")
	for i, index := range []int{0, 1, 2, 3, 3, 2, 1, 0} {
		b := rows[i*n : (i+1)*n]
		for j, r := range b {
			p := i / 4
			check(r.block == b[0].block && r.variant == names[index] && r.stage == "check" && r.pass == p+1 &&
				r.q == (j/2+p*3)%8+1 && r.opt == string("AD"[(j/2+j)%2]), "wrong combined order block %d answer %d", i, j)
			// The G factor can change elapsed time, but not how many
			// proposals are made and accepted for each input.
			if index%2 == 1 {
				// Adjacent pairs are (old, G) and (R, G+R) in either order.
				ref := rows[(i^1)*n+j]
				for _, k := range []string{"proposed", "verified", "tokens"} {
					check(ref.s[k] == r.s[k], "%s changed within %s for %d-%s", k, r.variant, r.q, r.opt)
				}
			}
		}
	}
	return names
}

func interactionReport(rows []sample) {
	names := comboNames(rows)
	fmt.Println("opt\tpass\tG\tGR\tsteps\told_ms\tG_ms\tR_ms\tGR_ms\tR_saved_ms\tR_after_G_saved_ms\tinteraction_ms\tGR_saved_ms")
	for _, opt := range []string{"A", "D"} {
		for _, pass := range []int{1, 2, 0} {
			var us [4]int
			steps := 0
			for i, v := range names {
				g := summarize(selectRows(rows, v, opt, pass, 0))
				if i == 0 {
					steps = g.steps()
				}
				check(steps > 0 && steps == g.steps() && g.s["decode_us"] > 0, "missing or unequal continuation counts")
				us[i] = g.s["decode_us"]
			}
			r0, rg := us[0]-us[2], us[1]-us[3]
			fmt.Printf("%s\t%d\t%s\t%s\t%d", opt, pass, names[1], names[3], steps)
			for _, x := range []int{us[0], us[1], us[2], us[3], r0, rg, rg - r0, us[0] - us[3]} {
				fmt.Printf("\t%.6f", .001*ratio(x, steps))
			}
			fmt.Println()
		}
	}
}
