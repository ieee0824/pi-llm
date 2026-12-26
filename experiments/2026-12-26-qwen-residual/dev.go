//go:build qwf

package main

import (
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"os"
	"slices"
	"time"
)

// No fitting from external text. Compare only selected development pages;
// held-out layers and the reserved embedding pages do not enter the loop.
func init() { commands["probe"] = probe }
func probe(_ []string) {
	model := original()
	old := openData(oldFile, true)
	log, e := os.Create(path("probe.csv"))
	check(e)
	fmt.Fprintln(log, "matrix,row,role,method,n,bytes,qfc_bytes")
	start := time.Now()
	totals := map[string]int{}
	var names []string
	total, ref, pages := 0, 0, 0
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			old.get(t.Rows * 2)
			continue
		}
		blocks(model, t, func(row, m, k int, raw, sc []byte) {
			mult, digits := old.chunk()
			pg := page{t, row, m, k, sc, nil}
			if pg.hold() {
				return
			}
			if (layer(t) == -1 && row/rowsPerBlock%14 != 0) || (layer(t) >= 0 && layer(t)%7 != 0) {
				return
			}
			if t.Key == q.Emb && mult[0] == 3 {
				p := mult[1:]
				pg.refs = decodeRefs(&p, row, m, k/q.G)
			}
			a := codes(raw, m, k)
			pages++
			total += len(a)
			ref += len(digits)
			write := func(name string, n int) {
				if totals[name] == 0 {
					names = append(names, name)
				}
				totals[name] += n
				fmt.Fprintf(log, "%s,%d,%s,%s,%d,%d,%d\n", t.Key, row, role(t), name, len(a), n, len(digits))
			}
			checkOne := func(name string, p []byte, c parts, bin int, codec string) {
				must(c.bytes() == len(p), "size")
				v := decoders[codec](pg, p, bin)
				if codec != "direct" && codec != "flag" {
					fillRefs(model, pg, v)
				}
				must(slices.Equal(a, v), "bad reconstruction "+name)
				write(name, len(p)+1)
			}
			for config := 0; config < 16; config++ {
				p, c := packEnds(pg, a, 3, byte(config))
				checkOne(fmt.Sprintf("ends3-%02d", config), p, c, 3, "ends")
			}
			for _, codec := range []string{"direct", "flag", "ends"} {
				for _, b := range []int{2, 3} {
					p, c := encoders[codec](pg, a, b)
					checkOne(fmt.Sprintf("%s%d", codec, b), p, c, b, codec)
				}
			}
		})
	}
	check(log.Close())
	fmt.Printf("dev sample %d pages, %d coefficients, QFC1 codes %d B, %v\n", pages, total, ref, time.Since(start))
	for _, name := range names {
		fmt.Printf("%s %d B delta %+d\n", name, totals[name], totals[name]-ref)
	}
}
