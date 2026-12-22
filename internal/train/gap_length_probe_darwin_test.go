//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"encoding/csv"
	"fmt"
	"math/bits"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// Four question bits per mask, two free readouts per set of weights.
type gdCounts struct {
	Exact, First, Changed [2]uint8
	Position              [2]uint8
}

func gdMasks(a [4]cxResult, text, prior [4][2]string, compare bool) gdCounts {
	var z gdCounts
	for k, row := range a {
		for i := range 2 {
			if row.Exact&(1<<i) != 0 {
				z.Exact[i] |= 1 << k
			}
			if row.First&(1<<i) != 0 {
				z.First[i] |= 1 << k
			}
			if row.Position[i] != 0 {
				z.Position[i] |= 1 << k
			}
			if compare && text[k][i] != prior[k][i] {
				z.Changed[i] |= 1 << k
			}
		}
	}
	return z
}

type gdReport struct {
	Name, Weight, Gate, Input, Schedule, Outputs, ProseHash string
	Groups                                                  [][gdSize]gdCounts
	Text                                                    [][2]cxText
}

func gdRead(t *testing.T, path, arm string, seed int, sets []gdSet) gdReport {
	var v gdReport
	key := pgName(arm, seed)
	pgJSON(path+key+"-eval.json", &v)
	if v.Name != key || len(v.Weight) != 64 || len(v.Gate) != 64 || len(v.Outputs) != 64 || v.Input != gdManifest || v.Schedule != crHash(sets) || len(v.Groups) != len(sets) {
		t.Fatal("identity", key)
	}
	if arm == "Point" {
		if len(v.Text) != 0 || v.ProseHash != "" {
			t.Fatal("unplanned prose")
		}
	} else if len(v.Text) != 256 || len(v.ProseHash) != 64 {
		t.Fatal("prose", key)
	}
	for j, s := range sets {
		for i, row := range v.Groups[j] {
			for k := range 2 {
				if row.Exact[k]&^row.First[k] != 0 || row.First[k] > 15 || row.Position[k] > 15 || row.Changed[k] > 15 {
					t.Fatal("invalid masks")
				}
				if s.Gap.N != 15 {
					if row.Changed[k] != 0 {
						t.Fatal("wrong comparison")
					}
				} else {
					other := v.Groups[j-1][i]
					if (row.Exact[k]^other.Exact[k])&^row.Changed[k] != 0 || row.Changed[k]&other.Exact[k]&row.Exact[k] != 0 {
						t.Fatal("answer change")
					}
				}
			}
		}
	}
	for _, a := range v.Text {
		for k, w := range a {
			if w.Correct < 0 || w.Correct > 64 || w.Event < 0 || w.Event > 1 || w.Dup4 < 0 || w.Dup4 > 44 || w.Distinct < 1 || w.Distinct > 48 || !(w.Bits > 0) || !finite(w.Bits+w.FreeBorrow+w.Borrow) || k == 0 && w.Borrow+w.FreeBorrow != 0 {
				t.Fatal("prose score")
			}
		}
	}
	return v
}
func gdCheckFiles(t *testing.T, prefix string, v gdReport) {
	if pgHash(t, prefix+"-answers-local.csv") != v.Outputs || v.ProseHash != "" && pgHash(t, prefix+"-local.csv") != v.ProseHash {
		t.Fatal("local output differs")
	}
}
func gdMeasure(t *testing.T, arm string, seed int, m *model, c pixelCodec, g pixelGate, f cxFit) gdReport {
	start := time.Now()
	key := pgName(arm, seed)
	path := gdRoot + key
	sets := gdSets(arm == "Point")
	if _, e := os.Stat(path + "-eval.json"); e == nil {
		v := gdRead(t, gdRoot, arm, seed, sets)
		if v.Gate != f.Gate || v.Weight != f.Weight {
			t.Fatal("wrong gate")
		}
		gdCheckFiles(t, path, v)
		fmt.Println("checked", key)
		return v
	} else if !os.IsNotExist(e) {
		t.Fatal(e)
	}
	v := gdReport{Name: key, Gate: f.Gate, Weight: f.Weight, Input: gdManifest, Schedule: crHash(sets), Groups: make([][gdSize]gdCounts, len(sets))}
	var ref cxReport
	if arm == "Point" {
		ref = cxLoadEval(t, cxRoot, arm, seed)
	}
	var data strings.Builder
	w := csv.NewWriter(&data)
	mustWiki(w.Write([]string{"style", "family", "length", "topic", "scene", "q", "prompt", "expected", "vocab", "copy"}))
	var previous [gdSize][4][2]string
	for j, set := range sets {
		var answers [gdSize][4]cxResult
		var reply [gdSize][4][2]string
		pgParallel(gdSize, func(i int) { answers[i], reply[i] = cxScore(m, c, set.Rows[i], g.Coefficients) })
		if arm == "Point" && j == 0 && !slices.Equal(ref.Answer[5*gdSize:6*gdSize], answers[:]) {
			t.Fatal("previous U00 not reproducible")
		}
		var exact, all [2]int
		change := set.Gap.N == 15
		if change && (sets[j-1].Gap.N != 14 || sets[j-1].Gap.Family != set.Gap.Family || sets[j-1].Style != set.Style) {
			t.Fatal("comparison order")
		}
		for i, h := range set.Rows {
			if change {
				prev := sets[j-1].Rows[i]
				if arm != "Point" && strings.Replace(h.Gap, "、", "", 1) != prev.Gap {
					t.Fatal("not just a comma")
				}
				prev.Gap = h.Gap
				if prev != h {
					t.Fatal("unmatched questions")
				}
			}
			a := gdMasks(answers[i], reply[i], previous[i], change)
			v.Groups[j][i] = a
			for k := range 2 {
				exact[k] += bits.OnesCount8(a.Exact[k])
				all[k] += qBool(a.Exact[k] == 15)
			}
			for q, s := range reply[i] {
				gold := h.answer(q) + namesStop
				for z := range 2 {
					if (s[z] == gold) != (a.Exact[z]&(1<<q) != 0) {
						t.Fatal("incorrect grade")
					}
				}
				mustWiki(w.Write([]string{set.Style, set.Gap.Family, fmt.Sprint(set.Gap.N), h.Topic, fmt.Sprint(i), fmt.Sprint(q), h.prompt(q), gold, s[0], s[1]}))
			}
		}
		previous = reply
		fmt.Printf("%s %s %s %s %d exact=%v/384 all=%v/96 %.1fs\n", time.Now().Format(time.RFC3339), key, set.Style, set.Gap.Family, set.Gap.N, exact, all, time.Since(start).Seconds())
	}
	w.Flush()
	mustWiki(w.Error())
	file := path + "-answers-local.csv"
	mustWiki(os.WriteFile(file, []byte(data.String()), 0600))
	v.Outputs = pgHash(t, file)
	if arm != "Point" {
		var normal [][]symbol
		rnRead(cxRoot+"natural.jsonl", func(x namesExcerpt) { normal = append(normal, c.encode(x.Text)) })
		if len(normal) != 256 {
			t.Fatal("normal")
		}
		v.Text = make([][2]cxText, len(normal))
		output := make([][2]string, len(normal))
		pgParallel(len(normal), func(n int) { v.Text[n], output[n] = cxTextScore(m, c, normal[n], g.Coefficients) })
		if arm == "Cross" && !slices.Equal(v.Text, cxLoadEval(t, cxRoot, arm, seed).Prose) {
			t.Fatal("Cross control changed")
		}
		var lines strings.Builder
		writer := csv.NewWriter(&lines)
		mustWiki(writer.Write([]string{"source", "index", "prefix", "vocab", "copy"}))
		for j, x := range output {
			mustWiki(writer.Write([]string{pgDocs[j/128], fmt.Sprint(j % 128), pgText(c, normal[j][:16]), x[0], x[1]}))
		}
		writer.Flush()
		mustWiki(writer.Error())
		file = path + "-local.csv"
		mustWiki(os.WriteFile(file, []byte(lines.String()), 0600))
		v.ProseHash = pgHash(t, file)
	}
	mustWiki(saveJSON(path+"-eval.json", v))
	gdCheckFiles(t, path, gdRead(t, gdRoot, arm, seed, sets))
	fmt.Printf("checked %s %.1fs\n", key, time.Since(start).Seconds())
	return v
}
func TestGapLengthProbe(t *testing.T) {
	k := os.Getenv("GD_PROBE")
	if k == "" {
		t.Skip("GD_PROBE=42,77,123")
	}
	t.Chdir("../..")
	gdInputs(t)
	for _, seed := range ulSeed(k) {
		m, c, weight := cxModel(t, "Point", seed)
		g, f := cxGetGate(t, "Point", seed)
		if f.Weight != weight {
			t.Fatal("wrong model")
		}
		gdMeasure(t, "Point", seed, m, c, g, f)
	}
}
