//go:build qwf

package main

import (
	"bytes"
	"fmt"
	"os"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// Read the physical stream boundaries instead of inferring a per-frame
// overhead from the number of groups. Empty streams have only a length.
type overhead struct {
	lengths, states, tables, words int
}

func (c overhead) total() int { return c.lengths + c.states + c.tables + c.words }
func (c *overhead) read(p *[]byte, alphabet int) {
	n := int(q.LE.Uint32(takeData(p, 4)))
	takeData(p, n)
	c.lengths += 4
	if n > 0 {
		must(n >= 16+2*alphabet && n%2 == 0, "malformed rANS frame")
		c.states += 16
		c.tables += 2 * alphabet
		c.words += n - 16 - 2*alphabet
	}
}
func expenses(pg page, data []byte, plan blockCost) (overhead, []byte) {
	codec, bw := profile(data[0])
	must(codec == "tune" || codec == "ends", "not an extrema stream")
	p := data[2:]
	positions := []byte{data[1]}
	var counts [16]int
	for _, tag := range groupTags(pg, data[1]) {
		if tag != 255 {
			counts[tag]++
		}
	}
	var c overhead
	for _, count := range counts {
		if count == 0 {
			continue
		}
		before := p
		ns := getCounts(&p, count)
		var hits [2]int
		for _, n := range ns {
			hits[min(n, 1)]++
		}
		for _, n := range hits {
			getCounts(&p, n)
		}
		positions = append(positions, before[:len(before)-len(p)]...)
		if bw == 4 {
			c.read(&p, 14)
		} else {
			c.read(&p, 1<<bw)
			c.read(&p, 8-(1<<(bw-1)))
			c.read(&p, 8-(1<<(bw-1)))
		}
	}
	positions = append(positions, p...)
	must(len(positions) == plan.Position && c.total() == plan.Base+plan.Corrections, "inconsistent stream sizes")
	return c, positions
}

func init() { commands["audit"] = auditExpenses }

func auditExpenses(_ []string) {
	model := original()
	a, b := openData(path("best.qrs"), false), openData(path("same4.qrs"), false)
	ac, bc := readPrices("best"), readPrices("same4")
	log, e := os.Create(path("audit.csv"))
	check(e)
	fmt.Fprintln(log, "matrix,row,method,configuration,identical_position_B,split_lengths_B,control_lengths_B,split_states_B,control_states_B,split_tables_B,control_tables_B,split_words_B,control_words_B,delta_B")
	n, verified := 0, 0
	var delta overhead
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			must(bytes.Equal(a.get(t.Rows*2), b.get(t.Rows*2)), "different vectors")
			continue
		}
		blocks(model, t, func(row, m, k int, raw, sc []byte) {
			pg := page{t, row, m, k, sc, nil}
			mult, v := a.chunk()
			other, w := b.chunk()
			must(bytes.Equal(mult, other) && v[1] == w[1], "different side data")
			if t.Key == q.Emb && mult[0] == 3 {
				p := mult[1:]
				pg.refs = decodeRefs(&p, row, m, k/q.G)
			}
			x, pos := expenses(pg, v, ac[n])
			y, checkPos := expenses(pg, w, bc[n])
			must(bytes.Equal(pos, checkPos), "different extrema stream")
			verified += len(pos)
			delta.lengths += x.lengths - y.lengths
			delta.states += x.states - y.states
			delta.tables += x.tables - y.tables
			delta.words += x.words - y.words
			_, e := fmt.Fprintf(log, "%s,%d,%s,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d\n",
				t.Key, row, ac[n].name, v[1], len(pos), x.lengths, y.lengths, x.states, y.states,
				x.tables, y.tables, x.words, y.words, x.total()-y.total())
			check(e)
			n++
		})
	}
	check(log.Close())
	must(n == 339 && len(a.data)+len(b.data) == 0, "incomplete audit")
	fmt.Printf("best minus same4: %d pages, %d identical position bytes, lengths %+d B, states %+d B, tables %+d B, words %+d B, total %+d B\n", n, verified, delta.lengths, delta.states, delta.tables, delta.words, delta.total())
}
