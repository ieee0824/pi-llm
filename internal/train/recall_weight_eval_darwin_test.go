//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

var awArms = []string{"Raw", "Key", "Fit", "Switch"}
var awParts = []string{"all", "seen", "unseen", "first16", "last16"}

type awScore struct {
	ncLoss
	Lambda float64
}
type awStory struct {
	ncGenScore
	First, Last, Sum float64
}
type awRecord struct {
	Hash      string
	Generated [4]awStory
	Score     [4][5]awScore
}
type awResult struct {
	Fit  awFit
	Rows []awRecord
}

func awTeacher(m *model, c pixelCodec, row []symbol, fit awFit) (v [4][5]awScore) {
	awDecode(m, c, row, func(j, id int, z recallPair) {
		b := -math.Log2(z.p[id])
		for k, w := range fit.amounts(z.x) {
			loss := -math.Log2(z.probability(id, w))
			if !finite(loss) {
				panic("mixture loss")
			}
			ok := z.best(w) == id
			for s, active := range []bool{true, z.q[id] > 0, z.q[id] == 0, j < 16, j >= 16} {
				if active {
					a := &v[k][s]
					a.score(loss, b, ok)
					a.Lambda += w
				}
			}
		}
	})
	return v
}

func awFree(m *model, c pixelCodec, prompt []symbol, fit awFit, k int) (string, awStory) {
	var info awStory
	tr := &tape{eval: true}
	d := decoder(m, c)
	h, mem := recallStart(d, prompt)
	var out strings.Builder
	for i := range ncGen {
		z, err := newRecallPair(tr.linear(m.emb, h).x[256:], h.x, mem)
		mustWiki(err)
		w := fit.amounts(z.x)[k]
		if i < 16 {
			info.First += w
		}
		if i >= ncGen-16 {
			info.Last += w
		}
		info.Sum += w
		id := z.best(w)
		out.WriteRune(c.letters[id])
		if i+1 < ncGen {
			h = d.push(symbol{id + 256, -1, -1, -1})
		}
	}
	return out.String(), info
}
func awCheck(t *testing.T, d awResult, c pixelCodec, test [][]symbol) {
	rows := pgCSV(t, awRoot+d.Fit.Name+"-local.csv", 7)
	if len(rows) != len(test) || len(rows) != len(d.Rows) {
		t.Fatal("rows")
	}
	for i, r := range d.Rows {
		row := rows[i]
		if row[0] != pgDocs[i/awN] || qInt(row[1]) != i%awN || pgText(c, test[i][:ncPrefix]) != row[2] || ulDigest(pgText(c, test[i])) != r.Hash {
			t.Fatal("input", i)
		}
		for k, z := range r.Generated {
			if z.ncGenScore != ncClassify(row[2], row[3+k]) {
				t.Fatal("output", i, k)
			}
		}
	}
}
func TestRecallWeightEval(t *testing.T) {
	awModels(t, "AW_EVAL", func(name string, m *model, c pixelCodec, w string) {
		f := awReadFit(t, awRoot, name, w)
		rows := awLoad(t, c, "test")
		path := awRoot + name
		if _, e := os.Stat(path + "-eval.json"); e == nil {
			var x awResult
			pgJSON(path+"-eval.json", &x)
			if x.Fit != f {
				t.Fatal("different fit", name)
			}
			awCheck(t, x, c, rows)
			fmt.Println("checked", name)
			return
		} else if !os.IsNotExist(e) {
			t.Fatal(e)
		}
		start := time.Now()
		x := awResult{f, make([]awRecord, len(rows))}
		local := make([][]string, len(rows))
		for part := range pgDocs {
			pgParallel(awN, func(i int) {
				i += part * awN
				a := rows[i]
				p := pgText(c, a[:ncPrefix])
				line := []string{pgDocs[part], fmt.Sprint(i % awN), p}
				r := &x.Rows[i]
				r.Hash = ulDigest(pgText(c, a))
				r.Score = awTeacher(m, c, a, f)
				for j := range awArms {
					s, gen := awFree(m, c, a[:ncPrefix], f, j)
					gen.ncGenScore = ncClassify(p, s)
					r.Generated[j] = gen
					line = append(line, s)
				}
				local[i] = line
			})
			var bpc [4]float64
			var cycles, hits [4]int
			for _, r := range x.Rows[part*awN : (part+1)*awN] {
				for j, g := range r.Generated {
					bpc[j] += r.Score[j][0].Bits / (awN * ncTail)
					hits[j] += r.Score[j][0].Hits
					cycles[j] += g.Event
				}
			}
			fmt.Printf("%s %s %s bpc=%.5f hits=%v cycles=%v %.1fs\n", time.Now().Format(time.RFC3339), name, pgDocs[part], bpc, hits, cycles, time.Since(start).Seconds())
		}
		var raw bytes.Buffer
		dst := csv.NewWriter(&raw)
		mustWiki(dst.Write(append([]string{"source", "row", "prompt"}, awArms...)))
		mustWiki(dst.WriteAll(local))
		mustWiki(os.WriteFile(path+"-local.csv", raw.Bytes(), 0600))
		awCheck(t, x, c, rows)
		mustWiki(saveJSON(path+"-eval.json", x))
		var saved awResult
		pgJSON(path+"-eval.json", &saved)
		if !slices.Equal(x.Rows, saved.Rows) || x.Fit != saved.Fit {
			t.Fatal("numeric roundtrip")
		}
	})
}
