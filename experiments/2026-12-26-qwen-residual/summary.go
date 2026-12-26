//go:build qwf

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
)

func init() {
	commands["report"] = residualReport
	commands["replay"] = replaySelected
	commands["winners"] = replaySelected
	commands["html"] = func(_ []string) { render(recordDir) }
}

const recordDir = "experiments/2026-12-26-qwen-residual"

func digest(file string) string {
	f, e := os.Open(file)
	check(e)
	defer f.Close()
	h := sha256.New()
	_, e = io.Copy(h, f)
	check(e)
	return fmt.Sprintf("%x", h.Sum(nil))
}

func residualReport(_ []string) {
	labels := append(append([]string{}, profiles...), "split0", "hybrid0", "split", "hybrid", "best", "bestMix", "same4", "tune4")
	rows := readCSV("flat2")
	pageTable := [][]string{append([]string{"matrix", "layer", "role", "first_row", "rows", "columns", "initial_holdout", "scale_refs_B", "QFC1_B"}, labels...)}
	for _, r := range rows {
		pageTable = append(pageTable, append(r[:7:7], r[13], r[17]))
	}
	out, e := os.Create(path("sizes.csv"))
	check(e)
	fmt.Fprintln(out, "name,file_B,saved_vs_QW41_B,saved_pct,delta_vs_QFC1_B,code_B,base_B,position_B,correction_B,old_payload_B,method_B,scales_refs_B,vectors_B,headers_B,matched_tiles,spills,dev_delta_B,held_delta_B,held_wins,held_pages,two_bit_pages,three_bit_pages,old_pages,unsplit_control_pages,sha256")
	const ref = 276739223
	for _, label := range labels {
		costs := readPrices(label)
		var base, pos, corr, previous, total, mult, spills, matched, dev, test, wins, nt, n2, n3, nOld, n4 int
		for i, c := range costs {
			row := pageTable[i+1]
			must(c.mult == number(row[7]) && c.ref == number(row[8]), "incompatible page")
			pageTable[i+1] = append(row, strconv.Itoa(c.total))
			switch {
			case c.name == "QFC1":
				previous += c.Base
				nOld++
			case c.name == "ends4":
				base += c.Base
				n4++
			case strings.HasSuffix(c.name, "2"):
				base += c.Base
				n2++
			case strings.HasSuffix(c.name, "3"):
				base += c.Base
				n3++
			default:
				panic("bad mode")
			}
			pos += c.Position
			corr += c.Corrections
			total += c.total
			mult += c.mult
			spills += c.Spills
			matched += c.Matched
			if row[6] == "true" {
				test += c.total - c.ref
				nt++
				if c.total < c.ref {
					wins++
				}
			} else {
				dev += c.total - c.ref
			}
		}
		name := path(label + ".qrs")
		stat, e := os.Stat(name)
		check(e)
		size := int(stat.Size())
		must(size == total+mult+143104+2848 && size == ref+dev+test && total == base+pos+corr+previous+339, "accounting error")
		_, e = fmt.Fprintf(out, "%s,%d,%d,%.6f,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%s\n",
			label, size, q.Size-size, pct(q.Size-size, q.Size), size-ref, total, base, pos, corr, previous, 339, mult, 143104, 2848, matched, spills, dev, test, wins, nt, n2, n3, nOld, n4, digest(name))
		check(e)
	}
	check(out.Close())
	for _, key := range []string{"best", "bestMix"} {
		pageTable[0] = append(pageTable[0], key+"_selected")
		for i, x := range readPrices(key) {
			pageTable[i+1] = append(pageTable[i+1], x.name)
		}
	}
	pf, e := os.Create(path("pages.csv"))
	check(e)
	writer := csv.NewWriter(pf)
	check(writer.WriteAll(pageTable))
	check(pf.Close())

	// Independent consistency check between int8 dot tests and the survey.
	nz := map[string]int{}
	for _, r := range readCSV("sparsity") {
		if r[0] == "matrix" && r[3] == "center" {
			nz[r[1]+"/"+r[2]] = number(r[5])
		}
	}
	dots := 0
	for _, r := range readCSV("dots") {
		key := r[0] + "/" + r[1]
		expected, ok := nz[key]
		must(ok && number(r[3]) == expected && number(r[4]) == 0, "dot report mismatch")
		delete(nz, key)
		dots += number(r[2])
	}
	must(len(nz) == 0 && dots == 2*q.Weights/32, "incomplete dots")
	fmt.Println("verified", len(labels), "archives, 339 pages each, and", dots, "integer dot products")
	render(residualDir)
}

// Rebuild a winner directly from the source, not by extracting previously
// encoded pages. The old archive supplies only the fixed reference side
// streams (and the fallback digits for explicitly selected QFC1 pages).
func replaySelected(args []string) {
	must(len(args) > 0, "replay best bestMix")
	model := original()
	old := openData(oldFile, true)
	fromRecord := os.Args[1] == "winners"
	var out []*writer
	var plan [][][]string
	expected := map[string]string{}
	for _, r := range readTable(recordDir + "/sizes.csv") {
		expected[r[0]] = r[len(r)-1]
	}
	for i, name := range args {
		must(name == "best" || name == "bestMix", "replay only selected archives")
		must(expected[name] != "" && slices.Index(args, name) == i, "missing or duplicate winner")
		mode := name + "-repeat"
		file := path(name + ".csv")
		if fromRecord {
			mode = name
			file = recordDir + "/" + name + ".csv"
		}
		plan = append(plan, readTable(file))
		out = append(out, startWriter(mode, model))
	}
	n := 0
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			v := old.get(t.Rows * 2)
			for _, w := range out {
				w.add(v)
				w.vectors += len(v)
			}
			continue
		}
		blocks(model, t, func(row, m, k int, raw, sc []byte) {
			pg := page{t, row, m, k, sc, nil}
			mult, v := old.chunk()
			if t.Key == q.Emb && mult[0] == 3 {
				p := mult[1:]
				pg.refs = decodeRefs(&p, row, m, k/q.G)
			}
			a := codes(raw, m, k)
			type encoded struct {
				data []byte
				c    parts
			}
			cache := map[string]encoded{"QFC1": {v, parts{Base: len(v) - 1}}}
			for j, w := range out {
				entry := plan[j][n]
				must(entry[0] == t.Key && number(entry[3]) == row, "mismatched plan")
				want := price(entry)
				if _, ok := cache[want.name]; !ok {
					for ix, label := range profiles {
						if want.name == label {
							id := byte(firstSplit + ix)
							codec, bits := profile(id)
							p, c := encoders[codec](pg, a, bits)
							cache[label] = encoded{append([]byte{id}, p...), c}
							break
						}
					}
				}
				item, ok := cache[want.name]
				must(ok && len(item.data) == want.total && item.c == want.parts, "wrong replay cost")
				w.putPage(pg, mult, item.data, item.c, len(v))
			}
			n++
			if n%75 == 0 {
				fmt.Println("re-encoded", n, "pages")
			}
		})
	}
	must(n == 339 && len(old.data) == 0, "incomplete replay")
	for i, w := range out {
		must(len(plan[i]) == n, "extra plan entries")
		w.closeAndCheck(model)
		s := digest(path(w.label + ".qrs"))
		must(s == expected[args[i]], "archive differs from recorded hash")
		if !fromRecord {
			must(s == digest(path(args[i]+".qrs")), "archive is not deterministic")
		}
		fmt.Println(args[i], s, "reproduced")
	}
}

func render(dir string) {
	tmpl, e := os.ReadFile(recordDir + "/report.tmpl")
	check(e)
	for _, name := range []string{"sizes", "sparsity", "pages", "audit"} {
		data, e := os.ReadFile(dir + "/" + name + ".csv")
		check(e)
		must(!bytes.ContainsAny(data, "<>&\x60$\\\""), "unexpected CSV character")
		tmpl = bytes.ReplaceAll(tmpl, []byte("@@"+name+"@@"), data)
	}
	check(os.WriteFile(path("report.html"), tmpl, 0644))
}
