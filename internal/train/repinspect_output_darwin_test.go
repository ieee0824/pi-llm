//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// Store the original next-character trials separately. They use gold prefixes,
// unlike the self-generated continuations displayed alongside each other.
type riReuseSample struct {
	Score      rpAnswer
	Examples   string
	Third      [5]int
	ByDistance []rpAnswer `json:",omitempty"`
}
type riMixDetail struct {
	First, Last, Mean, Loss float64
	Hits                    int
}
type riContinuation struct {
	Adaptive map[string]map[int]map[string][]riMixDetail `json:",omitempty"`
	riDocument
	Reuse map[int][]riReuseSample `json:",omitempty"`
}

// Same standalone reader as the earlier experiments. Include the source
// continuation as a reference; it is never sent to the decoder.
func TestRepetitionOutputReader(t *testing.T) {
	mode := os.Getenv("FR_READER")
	if mode == "" {
		t.Skip("FR_READER=all")
	}
	riContinuationPage(t, mode, "output")
}

func TestRepetitionReuseReader(t *testing.T) {
	mode := os.Getenv("RP_READER")
	if mode == "" {
		t.Skip("RP_READER=all")
	}
	riContinuationPage(t, mode, "reuse")
}

func TestRepetitionDistanceReader(t *testing.T) {
	mode := os.Getenv("RD_READER")
	if mode == "" {
		t.Skip("RD_READER=all")
	}
	riContinuationPage(t, mode, "distance")
}

func riContinuationPage(t *testing.T, mode, prefix string) {
	t.Helper()
	t.Chdir("../..")
	c := pgCodec(t)
	var rows [][]symbol
	root, arms := frRoot, frModes
	reuse, distance := prefix != "output", prefix == "distance"
	bases := []string{"Calm", "New"}
	v := riContinuation{riDocument: riDocument{Seeds: pgSeeds}}
	if reuse {
		bases = []string{"Calm"}
		if distance {
			root, arms, rows = rdRoot, rdModes, rdRows(t, c)
		} else {
			root, arms, rows = rpRoot, rpModes, rpRows(t, c)
		}
		v.Reuse = map[int][]riReuseSample{}
	} else {
		rows = frRows(t, c)
	}
	if mode != "all" {
		prefix += "-preview"
		v.Seeds = ulSeed(mode)
		if !reuse {
			bases = []string{"New"}
		}
	}
	for _, base := range bases {
		p := riSet{ID: "out-" + base, Arms: arms, Trials: map[int]map[string][]riSentence{}}
		for _, r := range rows {
			p.Prompts = append(p.Prompts, pgText(c, r[:frOpen]))
		}
		for _, seed := range v.Seeds {
			name := pgName(base, seed)
			lines := pgCSV(t, root+name+"-local.csv", 9)
			if distance {
				var x rdResult
				pgJSON(root+name+"-eval.json", &x)
				if x.Name != name {
					t.Fatal("input", name)
				}
				rdCheck(t, x, c, rows)
				for i, z := range x.Rows {
					v.Reuse[seed] = append(v.Reuse[seed], riReuseSample{z.Score[1], lines[i][8], z.Third, z.Score[6:8]})
				}
			} else if reuse {
				var x rpResult
				pgJSON(root+name+"-eval.json", &x)
				if x.Name != name {
					t.Fatal("input", name)
				}
				rpCheck(t, x, c, rows)
				for i, z := range x.Rows {
					v.Reuse[seed] = append(v.Reuse[seed], riReuseSample{z.Score[1], lines[i][8], z.Third, nil})
				}
			} else {
				var x frResult
				pgJSON(root+name+"-eval.json", &x)
				if x.Name != name {
					t.Fatal("input", name)
				}
				frVerify(t, x, rows, c)
			}
			p.Trials[seed] = map[string][]riSentence{}
			for _, row := range lines {
				for k, arm := range arms {
					text := row[k+3]
					r := []rune(text)
					y := riSentence{Text: text, Period: onFirst(r).Period}
					for _, cut := range lrIntervals {
						w := r[cut[0]:cut[1]]
						m := onFirst(w)
						y.Pieces = append(y.Pieces, [4]int{m.Start, m.Period, m.Finish + m.Extra, pgDuplicates(w, 4)})
					}
					p.Trials[seed][arm] = append(p.Trials[seed][arm], y)
				}
			}
		}
		v.Panels = append(v.Panels, p)
	}
	v.writePage(t, prefix, bases)
}

func (v *riContinuation) writePage(t *testing.T, prefix string, bases []string) {
	t.Helper()
	table := riPhrases(t, &v.riDocument)
	data, e := json.Marshal(v)
	mustWiki(e)
	if bytes.Count(riPage, []byte("__DATA__")) != 1 || bytes.Contains(data, []byte("<")) {
		t.Fatal("unsafe data embedding")
	}
	page := bytes.Replace(riPage, []byte("__DATA__"), data, 1)
	mustWiki(os.WriteFile(riRoot+prefix+".html", page, 0600))
	mustWiki(os.WriteFile(riRoot+prefix+"-phrases.csv", table, 0600))
	fmt.Println(riRoot+prefix+".html", len(page), "bytes", len(v.Seeds), "seeds", strings.Join(bases, ","))
}

func TestRepetitionWeightReader(t *testing.T) {
	mode := os.Getenv("AW_READER")
	if mode == "" {
		t.Skip("AW_READER=all")
	}
	t.Chdir("../..")
	c := pgCodec(t)
	rows := awLoad(t, c, "test")
	var prompts []string
	for _, r := range rows {
		prompts = append(prompts, pgText(c, r[:ncPrefix]))
	}
	bases := []string{"New", "Calm"}
	prefix := "memory-weight"
	v := riContinuation{riDocument: riDocument{Seeds: pgSeeds}, Adaptive: map[string]map[int]map[string][]riMixDetail{}}
	if mode != "all" {
		prefix += "-preview"
		v.Seeds = ulSeed(mode)
		bases = bases[:1]
	}
	for _, base := range bases {
		p := riSet{ID: "memory-" + base, Arms: awArms, Prompts: prompts, Trials: map[int]map[string][]riSentence{}}
		v.Adaptive[p.ID] = map[int]map[string][]riMixDetail{}
		for _, seed := range v.Seeds {
			name := pgName(base, seed)
			var x awResult
			pgJSON(awRoot+name+"-eval.json", &x)
			if x.Fit != awReadFit(t, awRoot, name, x.Fit.Weight) {
				t.Fatal(name)
			}
			awCheck(t, x, c, rows)
			data := pgCSV(t, awRoot+name+"-local.csv", 7)
			trial := map[string][]riSentence{}
			info := map[string][]riMixDetail{}
			for i, row := range data {
				for j, arm := range awArms {
					s := row[j+3]
					hit := onFirst([]rune(s))
					z := x.Rows[i].Generated[j]
					r := x.Rows[i].Score[j][0]
					trial[arm] = append(trial[arm], riSentence{Text: s, Start: hit.Start, Period: hit.Period, End: hit.Finish + hit.Extra, Dup4: z.Dup4, Hits: z.FromPrompt})
					info[arm] = append(info[arm], riMixDetail{z.First / 16, z.Last / 16, z.Sum / ncGen, r.Bits / ncTail, r.Hits})
				}
			}
			p.Trials[seed] = trial
			v.Adaptive[p.ID][seed] = info
		}
		v.Panels = append(v.Panels, p)
	}
	v.writePage(t, prefix, bases)
}
