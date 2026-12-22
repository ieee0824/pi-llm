//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
)

type ncPoint struct {
	Mix  ncMix
	Bits float64
}

func ncGrid() []ncPoint {
	grid := []ncPoint{{}}
	for _, lambda := range ncLambdas {
		for _, scale := range append([]float64{0}, ncScales...) {
			grid = append(grid, ncPoint{Mix: ncMix{lambda, scale}})
		}
	}
	return grid
}
func ncChoose(grid []ncPoint) [6]ncMix {
	best := [2]float64{math.Inf(1), math.Inf(1)}
	var settings [6]ncMix
	for _, v := range grid[1:] {
		index := qBool(v.Mix.Scale > 0)
		if v.Bits < best[index] {
			best[index] = v.Bits
			settings[1+index] = v.Mix
		}
	}
	settings[3] = settings[2]
	settings[4] = ncMix{Lambda: settings[2].Lambda}
	settings[5] = settings[2]
	return settings
}
func ncCalibrate(m *model, c pixelCodec, dev [][]symbol) []ncPoint {
	result := make([][]ncPoint, len(dev))
	pgParallel(len(dev), func(j int) {
		a := dev[j]
		grid := ncGrid()
		d, mem := ncStart(m, c, a[:ncPrefix])
		for k := range ncTail {
			id := a[ncPrefix+k][0]
			h, z := ncQuery(d, a[ncCap+k])
			prob := ncProbabilities(z, 0)[id]
			for s, v := range grid {
				lam := v.Mix.Lambda
				grid[s].Bits -= math.Log2((1-lam)*prob + lam*mem.share(h, v.Mix.Scale, id))
			}
		}
		result[j] = grid
	})
	grid := ncGrid()
	for _, v := range result {
		for i, p := range v {
			grid[i].Bits += p.Bits
		}
	}
	return grid
}

// Record gains and losses separately so that a few long-tail events
// cannot be mistaken for an improvement on most characters.
type ncLoss struct {
	N, Hits, Better, Worse int
	Bits, Gain, Cost       float64
}

func (p *ncLoss) add(v ncLoss) {
	p.N += v.N
	p.Hits += v.Hits
	p.Better += v.Better
	p.Worse += v.Worse
	p.Bits += v.Bits
	p.Gain += v.Gain
	p.Cost += v.Cost
}
func (p *ncLoss) score(bits, original float64, ok bool) {
	p.N++
	p.Bits += bits
	p.Hits += qBool(ok)
	if bits < original {
		p.Better++
		p.Gain += original - bits
	}
	if bits > original {
		p.Worse++
		p.Cost += bits - original
	}
}

type ncGenScore struct {
	Hash                    string
	Event, Dup4, FromPrompt int
}
type ncRow struct {
	Digest string
	Out    [4]ncGenScore
}

var ncSplits = []string{"all", "first16", "last16", "seen", "unseen", "han"}

type ncMetrics [6][6]ncLoss // mode, split
type ncResult struct {
	Base, Name, Weight, Manifest string
	Seed                         int
	Dev                          []ncPoint
	Mix                          [6]ncMix
	Stats                        [2]ncMetrics
	Rows                         []ncRow
}

func ncTeacher(c pixelCodec, a []symbol, mem, other ncMemory, d *pixelDecoder, settings [6]ncMix) ncMetrics {
	var out ncMetrics
	rolling := mem
	for k := range ncTail {
		id := a[ncPrefix+k][0]
		h, z := ncQuery(d, a[ncCap+k])
		p, raw := ncProbabilities(z, 0), namesTop(z)
		base := -math.Log2(p[id])
		seen := slices.ContainsFunc(a[:ncPrefix], func(v symbol) bool { return v[0] == id })
		for mode, cfg := range settings {
			memory := &mem
			if mode == 3 {
				memory = &rolling
			}
			if mode == 5 {
				memory = &other
			}
			best, gold := memory.answer(h, cfg, p, raw, id)
			for section, include := range [6]bool{true, k < 16, k >= 16, seen, !seen, unicode.Is(unicode.Han, c.letters[id-256])} {
				if include {
					out[mode][section].score(-math.Log2(gold), base, best == id)
				}
			}
			if mode == 3 && k == 0 && out[2][0] != out[3][0] {
				panic("past mismatch")
			}
		}
		rolling.slide(h, id)
	}
	return out
}
func ncClassify(opening, gen string) ncGenScore {
	r := []rune(gen)
	if len(r) != ncGen {
		panic("generation length")
	}
	val := ncGenScore{ulDigest(gen), qBool(onFirst(r).Period > 0), pgDuplicates(r, 4), 0}
	for i := range ncGen - 3 {
		val.FromPrompt += qBool(strings.Contains(opening, string(r[i:i+4])))
	}
	return val
}
func ncWeights(t *testing.T, base string, seed int) (*model, pixelCodec, string) {
	if base == "Calm" {
		return stModel(t, base, seed)
	}
	return mpModel(t, base, seed)
}
func ncVerifyText(t *testing.T, v ncResult, rows [][]symbol, c pixelCodec) {
	lines := pgCSV(t, ncRoot+v.Name+"-local.csv", 7)
	if len(lines) != len(rows) {
		t.Fatal("texts")
	}
	for i, l := range lines {
		if l[0] != pgDocs[i/ncN] || qInt(l[1]) != i%ncN || l[2] != pgText(c, rows[i][:ncPrefix]) || ulDigest(pgText(c, rows[i])) != v.Rows[i].Digest {
			t.Fatal("opening")
		}
		for k := range 4 {
			if ncClassify(l[2], l[3+k]) != v.Rows[i].Out[k] {
				t.Fatal("text mismatch", i, k)
			}
		}
		if []rune(l[5])[0] != []rune(l[6])[0] {
			t.Fatal("Key and Slide start")
		}
	}
}
func ncEval(t *testing.T, base string, seed int) {
	start := time.Now()
	m, c, w := ncWeights(t, base, seed)
	key := pgName(base, seed)
	path := ncRoot + key
	if _, e := os.Stat(path + "-eval.json"); e == nil {
		x := ncRead(t, ncRoot, base, seed)
		if x.Weight != w {
			t.Fatal("wrong model")
		}
		ncVerifyText(t, x, ncRows(t, c, "test"), c)
		fmt.Println("checked", key)
		return
	} else if !os.IsNotExist(e) {
		t.Fatal(e)
	}
	v := ncResult{Base: base, Seed: seed, Weight: w, Name: key, Manifest: ncManifest}
	v.Dev = ncCalibrate(m, c, ncRows(t, c, "dev"))
	v.Mix = ncChoose(v.Dev)
	fmt.Println(time.Now().Format(time.RFC3339), key, "Count,Key", v.Mix[1:3])
	rows := ncRows(t, c, "test")
	v.Rows = make([]ncRow, len(rows))
	texts := make([][]string, len(rows))
	stats := make([]ncMetrics, len(rows))
	pgParallel(len(rows), func(j int) {
		a := rows[j]
		opening := a[:ncPrefix]
		d, mem := ncStart(m, c, opening)
		_, other := ncStart(m, c, rows[j^1][:ncPrefix])
		stats[j] = ncTeacher(c, a, mem, other, d, v.Mix)
		ex := ncRow{Digest: ulDigest(pgText(c, a))}
		s := pgText(c, opening)
		local := []string{pgDocs[j/ncN], fmt.Sprint(j % ncN), s}
		for i, cfg := range v.Mix[:4] {
			output := ncContinue(m, c, opening, cfg, i == 3)
			ex.Out[i] = ncClassify(s, output)
			local = append(local, output)
		}
		texts[j] = local
		v.Rows[j] = ex
	})
	f, e := os.OpenFile(path+"-local.csv", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	mustWiki(e)
	writer := csv.NewWriter(f)
	mustWiki(writer.Write([]string{"source", "index", "prompt", "Raw", "Count", "Key", "Slide"}))
	mustWiki(writer.WriteAll(texts))
	mustWiki(f.Close())
	for j, metrics := range stats {
		for i, legs := range metrics {
			for k, s := range legs {
				v.Stats[j/ncN][i][k].add(s)
			}
		}
	}
	ncVerifyText(t, v, rows, c)
	mustWiki(saveJSON(path+"-eval.json", v))
	ncRead(t, ncRoot, base, seed)
	fmt.Printf("%s %s %.1fs", time.Now().Format(time.RFC3339), key, time.Since(start).Seconds())
	for k, name := range ncModes {
		sum := v.Stats[0][k][0]
		sum.add(v.Stats[1][k][0])
		fmt.Printf(" %s=%.5f", name, sum.Bits/float64(sum.N))
	}
	fmt.Println()
}
func TestPromptCacheEval(t *testing.T) {
	seeds := os.Getenv("NC_EVAL")
	if seeds == "" {
		t.Skip("NC_EVAL=42,77,123")
	}
	t.Chdir("../..")
	bases := ncBases
	if v := os.Getenv("NC_BASE"); v != "" {
		bases = strings.Split(v, ",")
	}
	for _, seed := range ulSeed(seeds) {
		for _, name := range bases {
			if !slices.Contains(ncBases, name) {
				t.Fatal("base")
			}
			ncEval(t, name, seed)
		}
	}
}
