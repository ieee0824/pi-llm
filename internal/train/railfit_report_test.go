package train

import (
	_ "embed"
	"html/template"
	"os"
	"strings"
	"testing"
)

//go:embed testdata/railfit.html
var fitPage string

func TestRailFitReport(t *testing.T) {
	arms := os.Getenv("RAIL_REPORT")
	if arms == "" {
		t.Skip("RAIL_REPORT=ABCD")
	}
	t.Chdir("../..")
	root := fitArchive
	if strings.HasPrefix(arms, "build:") {
		root = fitRoot
		arms = strings.TrimPrefix(arms, "build:")
	}
	rows := fitProbes()
	type sample struct {
		Pair   railPair
		Margin map[string][2]float64
	}
	data := struct {
		Arms                                      string
		Summary, Language, Delta, Effect, Overlap [][]string
		Examples                                  []sample
		Stories                                   map[string]map[string]string
		Completions                               map[string]map[string]string
		Training                                  map[string][][]string
	}{
		Arms:        arms,
		Summary:     fitCSV(t, root+"summary.csv"),
		Language:    fitCSV(t, root+"language.csv"),
		Delta:       fitCSV(t, root+"diff.csv"),
		Effect:      fitCSV(t, root+"effect.csv"),
		Overlap:     fitCSV(t, root+"overlap.csv"),
		Stories:     map[string]map[string]string{},
		Completions: map[string]map[string]string{},
		Training:    map[string][][]string{},
	}
	for _, r := range rows {
		if r.Condition != "seen" {
			data.Examples = append(data.Examples, sample{r, map[string][2]float64{}})
		}
	}
	for _, arm := range strings.Split(arms, "") {
		scores := readRail(t, root+arm+"-scores.csv", len(rows))
		for _, x := range data.Examples {
			s, ok := scores[x.Pair.id()]
			if !ok {
				t.Fatal(x.Pair.id())
			}
			x.Margin[arm] = [2]float64{s.Bits[0][1] - s.Bits[0][0], s.Bits[1][1] - s.Bits[1][0]}
		}
		if arm != "A" {
			data.Training[arm] = fitCSV(t, root+arm+".csv")
		}
		for _, v := range fitCSV(t, root+arm+"-free.csv") {
			if v[1] != "story" {
				key := v[4] + "　seed " + v[3]
				if data.Completions[key] == nil {
					data.Completions[key] = map[string]string{}
				}
				data.Completions[key][arm] = v[5]
				continue
			}
			k := v[4] + "　seed " + v[3]
			if data.Stories[k] == nil {
				data.Stories[k] = map[string]string{}
			}
			data.Stories[k][arm] = v[5]
		}
	}
	if len(data.Completions) != 128 || len(data.Stories) != 8 || len(data.Examples) != 640 {
		t.Fatal("incomplete report")
	}
	var page strings.Builder
	if e := template.Must(template.New("fit").Parse(fitPage)).Execute(&page, data); e != nil {
		t.Fatal(e)
	}
	if e := os.MkdirAll(fitRoot, 0755); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(fitRoot+"report.html", []byte(page.String()), 0644); e != nil {
		t.Fatal(e)
	}
}
