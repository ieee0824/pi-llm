package train

import (
	_ "embed"
	"html/template"
	"math"
	"os"
	"strings"
	"testing"
)

//go:embed testdata/raillora.html
var qHTML string

// The offline page includes every prompt and both candidates' ranks.
// It never needs the training corpus, the GPU or the checkpoint.
func TestQLoRAReport(t *testing.T) {
	t.Chdir("../..")
	root := qArchive
	patterns := qPatternArchive
	if os.Getenv("QL_REPORT") == "build" {
		root = qRoot
		patterns = qRoot
	}
	type question struct {
		Names        qPair
		Item         string
		Reverse      bool
		Text, Answer [4]string
	}
	type result struct {
		Top    string  `json:"t"`
		Rank   int     `json:"r"`
		Margin float64 `json:"d"`
		Choice int     `json:"c"`
	}
	data := struct {
		Plans, Sets                       []string
		Seeds                             []int
		Summary, Language, Overview, Diff [][]string
		Patterns                          [][]string
		Training                          map[string][][]string
		Questions                         map[string][]question
		Results                           map[string]map[string][][4]result
	}{
		Plans: qPlans, Sets: qSets, Seeds: qSeeds,
		Summary:   fitCSV(t, root+"summary.csv"),
		Language:  fitCSV(t, root+"language.csv"),
		Overview:  fitCSV(t, root+"overview.csv"),
		Diff:      fitCSV(t, root+"diff.csv"),
		Patterns:  fitCSV(t, patterns+"pattern-summary.csv"),
		Training:  map[string][][]string{},
		Questions: map[string][]question{},
		Results:   map[string]map[string][][4]result{},
	}
	if len(data.Patterns) != 3*len(qPatternSets) {
		t.Fatal("incomplete pattern study")
	}
	for _, set := range qSets {
		for _, g := range qData(set) {
			x := question{Names: g.Names, Item: g.Item, Reverse: g.Reverse}
			for j := range 4 {
				x.Text[j] = g.prompt(j)
				x.Answer[j] = g.answer(j)
			}
			data.Questions[set] = append(data.Questions[set], x)
		}
	}
	for _, plan := range qPlans {
		for _, id := range qRuns(plan) {
			scores := qRead(t, root+id+"-scores.csv", qSets)
			data.Results[id] = map[string][][4]result{}
			for _, set := range qSets {
				for _, g := range scores[set] {
					var x [4]result
					for j, r := range g {
						x[j] = result{r.top, r.rank, math.Round(r.margin*1000) / 1000, int(2*railWin(r.margin)) - 1}
					}
					data.Results[id][set] = append(data.Results[id][set], x)
				}
			}
			if id != "Base" {
				for _, r := range fitCSV(t, root+id+".csv") {
					if r[6] != "" {
						data.Training[id] = append(data.Training[id], []string{r[1], r[6], r[7]})
					}
				}
				if len(data.Training[id]) != 4 {
					t.Fatal(id)
				}
			}
		}
	}
	if len(data.Results)*len(qSets) != len(data.Summary) || len(data.Language) != len(data.Results) || len(data.Overview) != len(qPlans) {
		t.Fatal("incomplete results")
	}
	var buf strings.Builder
	if err := template.Must(template.New("report").Parse(qHTML)).Execute(&buf, data); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(qRoot, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(qRoot+"report.html", []byte(buf.String()), 0644); err != nil {
		t.Fatal(err)
	}
}
