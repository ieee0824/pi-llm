//go:build qwf

package main

import (
	"encoding/json"
	"fmt"
	"os"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

func readStudy(name string, dst any) {
	data, err := os.ReadFile(path(name + ".json"))
	check(err)
	check(json.Unmarshal(data, dst))
}
func trialsList() []trial {
	var trials []trial
	readStudy("dev", &trials)
	must(len(trials) == 14 && trials[0].ModelSHA == baseSHA, "need complete dev run")
	return trials
}
func loadTrial(t trial) []byte {
	if t.Name == "Q4" {
		return original()
	}
	b, e := q.CheckFile(path(t.Name+".sfm"), t.ModelSHA)
	check(e)
	return b
}

type sizeComparison struct {
	Name                                       string
	Zeros, ZeroGroups, CSR, Tile, Mask, Hybrid int
	File                                       archiveResult
}

// Encoder lengths including byte rounding, counts, pointers, flags,
// uncompressed scales and directory. Checked against the actual four files
// on the original Q4 in sweepSizes. No estimated Shannon sizes.
func structuralSizes(b []byte) sizeComparison {
	common := q.Header + 8 + 2*32 + q.Vectors*4 + q.Weights/q.G*4
	sizes := sizeComparison{CSR: common, Tile: common, Mask: common, Hybrid: common}
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			continue
		}
		blocks(b, t, func(r, m, k int, raw, sc []byte) {
			a := codes(raw, m, k)
			nnz, selected, values := 0, 0, 0
			groups := len(a) / q.G
			for i := range groups {
				cnt := 0
				for _, x := range a[i*q.G:][:q.G] {
					if x != 0 {
						cnt++
					}
				}
				nnz += cnt
				if cnt == 0 {
					sizes.ZeroGroups++
				}
				if cnt < 24 {
					selected++
					values += cnt
				} else {
					values += q.G
				}
			}
			sizes.Zeros += len(a) - nnz
			sizes.CSR += 8 + 4*(m+1) + ((3*nnz + 3) &^ 3)
			sizes.Tile += 8 + 12 + 2*(nnz+(m+127)/128*k)
			sizes.Mask += 8 + 4 + 4*groups + (nnz+1)/2
			sizes.Hybrid += 8 + 4 + (groups+7)/8 + 4*selected + (values+1)/2
		})
	}
	return sizes
}

func sweepSizes(mode int) {
	trials := trialsList()
	var out []sizeComparison
	for _, t := range trials {
		b := loadTrial(t)
		row := structuralSizes(b)
		row.Name = t.Name
		must(row.Zeros == 61154717+t.Removed, "zero mismatch")
		if t.Name == "Q4" {
			for key, n := range map[string]int{"csr": row.CSR, "tile": row.Tile, "mask": row.Mask, "mix": row.Hybrid} {
				var v archiveResult
				readStudy(key, &v)
				must(n == v.Bytes, "size estimate "+key)
			}
			readStudy(names[mode]+"-compact", &row.File)
		} else {
			row.File = compressFile(b, names[mode]+"-"+t.Name, mode, true)
		}
		must(row.File.ModelSHA == t.ModelSHA, "wrong file")
		out = append(out, row)
		save("sweep-"+names[mode]+".json", out)
		fmt.Printf("%s zeros %.4f%% mask %d mix %d %s %d\n", t.Name, 100*float64(row.Zeros)/q.Weights, row.Mask, row.Hybrid, names[mode], row.File.Bytes)
	}
	must(len(out) == len(trials), "missing candidates")
}
