//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

//go:embed testdata/repinspect-gap.html
var giPage []byte

type giScene struct {
	Topic string
	Fact  [2]string
	Ask   [2]string
	Gold  [4]string
}
type giExample struct {
	Style, Family string
	N             int
	Gap           string
	Cases         []giScene
	Answers       map[int]map[string][][4]string
}

func giRead(t *testing.T, seeds []int, pilot bool) []giExample {
	sets := gdSets(pilot)
	out := make([]giExample, len(sets))
	arms := gdArms
	if pilot {
		arms = []string{"Point"}
	}
	for j, s := range sets {
		g := giExample{s.Style, s.Gap.Family, s.Gap.N, s.Gap.Text, nil, map[int]map[string][][4]string{}}
		for _, h := range s.Rows {
			card := giScene{Topic: h.Topic, Ask: h.Ask}
			for k := range 4 {
				card.Gold[k] = h.answer(k) + namesStop
				head, ok := strings.CutSuffix(h.prompt(k), h.Gap+h.Ask[k%2])
				if !ok || k%2 == 1 && head != card.Fact[k/2] {
					t.Fatal("prompt")
				}
				card.Fact[k/2] = head
			}
			g.Cases = append(g.Cases, card)
		}
		for _, seed := range seeds {
			g.Answers[seed] = map[string][][4]string{}
		}
		out[j] = g
	}
	for _, seed := range seeds {
		for _, arm := range arms {
			v := gdRead(t, gdRoot, arm, seed, sets)
			prefix := gdRoot + v.Name
			gdCheckFiles(t, prefix, v)
			table := pgCSV(t, prefix+"-answers-local.csv", 10)
			if len(table) != len(sets)*gdSize*4 {
				t.Fatal("count")
			}
			for j, g := range out {
				for i, h := range g.Cases {
					var ans [2][4]string
					for k := range 4 {
						row := table[4*(j*gdSize+i)+k]
						if row[0] != g.Style || row[1] != g.Family || qInt(row[2]) != g.N || row[3] != h.Topic || qInt(row[4]) != i || qInt(row[5]) != k || row[6] != h.Fact[k/2]+g.Gap+h.Ask[k%2] || row[7] != h.Gold[k] {
							t.Fatal("local text")
						}
						for n := range 2 {
							ans[n][k] = row[8+n]
							hit := ans[n][k] == h.Gold[k]
							if hit != (v.Groups[j][i].Exact[n]&(1<<k) != 0) {
								t.Fatal("grade")
							}
							if g.N == 15 {
								prev := out[j-1]
								if prev.Cases[i] != h || (ans[n][k] != prev.Answers[seed][gdLabel(arm, n)][i][k]) != (v.Groups[j][i].Changed[n]&(1<<k) != 0) {
									t.Fatal("change flag")
								}
							}
						}
					}
					for n, a := range ans {
						key := gdLabel(arm, n)
						g.Answers[seed][key] = append(g.Answers[seed][key], a)
					}
				}
			}
		}
	}
	return out
}
func TestRepetitionGapReader(t *testing.T) {
	key := os.Getenv("REP_GAPS")
	if key == "" {
		t.Skip("REP_GAPS=all")
	}
	t.Chdir("../..")
	gdInputs(t)
	seeds := pgSeeds
	name := "gap.html"
	switch key {
	case "preview":
		seeds = []int{42, 77}
		name = "gap-preview.html"
	case "pilot":
		name = "gap-pilot.html"
	case "42":
		seeds = []int{42}
		name = "gap-42.html"
	case "all":
	default:
		t.Fatal("unknown mode")
	}
	items := giRead(t, seeds, true)
	if key == "all" || key == "42" {
		items = append(items, giRead(t, seeds, false)...)
	}
	data, e := json.Marshal(items)
	mustWiki(e)
	base, _, ok := bytes.Cut(riPage, []byte("</style>"))
	if !ok || bytes.Count(giPage, []byte("__DATA__")) != 1 || bytes.Contains(data, []byte("<")) {
		t.Fatal("template")
	}
	header := bytes.Replace(base, []byte("同じ書き出しの続き"), []byte("読点ひとつで変わる答え"), 1)
	page := bytes.Replace(giPage, []byte("__DATA__"), data, 1)
	blob := append(header, page...)
	mustWiki(os.WriteFile(riRoot+name, blob, 0600))
	fmt.Println(riRoot+name, len(blob), "bytes", len(seeds), "seeds", len(items), "sets")
}
