//go:build qwf

package main

import (
	"encoding/csv"
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"os"
	"slices"
	"strconv"
)

type blockCost struct {
	parts
	name             string
	offset           int64
	total, mult, ref int
}

func readCSV(name string) [][]string {
	return readTable(path(name + ".csv"))
}
func readTable(file string) [][]string {
	f, e := os.Open(file)
	check(e)
	defer f.Close()
	rows, e := csv.NewReader(f).ReadAll()
	check(e)
	return rows[1:]
}
func number(s string) int { n, e := strconv.Atoi(s); check(e); return n }
func price(r []string) blockCost {
	cost := parts{number(r[9]), number(r[10]), number(r[11]), number(r[14]), number(r[15])}
	total := number(r[16])
	must(total == cost.bytes()+1, "invalid page bytes")
	return blockCost{cost, r[7], 0, total, number(r[13]), number(r[17])}
}
func readPrices(name string) []blockCost {
	// Resolve the payload offsets independently from the recorded byte totals.
	rows := readCSV(name)
	off := 104
	var list []blockCost
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			off += 2 * t.Rows
			continue
		}
		for first := 0; first < t.Rows; first += rowsPerBlock {
			row := rows[len(list)]
			must(t.Key == row[0] && number(row[3]) == first, "bad page order")
			v := price(row)
			off += 8 + v.mult
			v.offset = int64(off)
			list = append(list, v)
			off += v.total
		}
	}
	st, err := os.Stat(path(name + ".qrs"))
	check(err)
	must(len(list) == len(rows) && int64(off+32) == st.Size(), "invalid directory")
	return list
}

func init() { commands["mix"] = mixPages }

func mixPages(args []string) {
	// Select with the actual encoded lengths, including the method byte.
	// File offsets and CSV tables are for repacking only; the result is
	// self-contained and has the same page format as every input.
	type choice struct {
		first int
		old   bool
		w     *writer
	}
	model := original()
	cfg := map[string]choice{
		"split0": {10, false, nil}, "hybrid0": {10, true, nil},
		"split": {16, false, nil}, "hybrid": {16, true, nil},
		"best": {len(profiles), false, nil}, "bestMix": {len(profiles), true, nil},
	}
	if len(args) == 0 {
		args = []string{"split0", "hybrid0", "split", "hybrid", "best", "bestMix"}
	}
	var out []choice
	for i, name := range args {
		c, ok := cfg[name]
		must(ok && slices.Index(args, name) == i, "bad mix name")
		c.w = startWriter(name, model)
		out = append(out, c)
	}
	ref := openData(oldFile, true)
	prices := make([][]blockCost, len(profiles))
	files := make([]*os.File, len(profiles))
	for i, name := range profiles {
		prices[i] = readPrices(name)
		f, e := os.Open(path(name + ".qrs"))
		check(e)
		defer f.Close()
		files[i] = f
	}
	n := 0
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			v := ref.get(t.Rows * 2)
			for _, c := range out {
				c.w.add(v)
				c.w.vectors += len(v)
			}
			continue
		}
		blocks(model, t, func(row, m, k int, raw, sc []byte) {
			pg := page{t, row, m, k, sc, nil}
			mult, old := ref.chunk()
			for _, c := range out {
				best := 0
				for i, x := range prices[:c.first] {
					cost := x[n]
					must(cost.name == profiles[i] && cost.mult == len(mult) && cost.ref == len(old), "incompatible source archive")
					if cost.total < prices[best][n].total {
						best = i
					}
				}
				v := prices[best][n]
				if c.old && len(old) <= v.total {
					c.w.putPage(pg, mult, old, parts{Base: len(old) - 1}, len(old))
				} else {
					data := make([]byte, v.total)
					_, err := files[best].ReadAt(data, v.offset)
					check(err)
					must(int(data[0]) == firstSplit+best, "mismatched page tag")
					c.w.putPage(pg, mult, data, v.parts, len(old))
				}
			}
			n++
		})
	}
	for _, c := range out {
		c.w.closeAndCheck(model)
	}
	fmt.Println("For mixed files the base field includes any retained QFC1 payloads, excluding the tag.")
}
