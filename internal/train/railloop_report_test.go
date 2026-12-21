package train

import (
	_ "embed"
	"html/template"
	"os"
	"strings"
	"testing"
)

//go:embed testdata/railloop.html
var loopHTML string

// Build an offline viewer with both candidate scores and sampled text.
// The browser never needs a model or access to the underlying corpus.
func TestRailLoopReport(t *testing.T) {
	t.Chdir("../..")
	list := os.Getenv("LOOP_REPORT")
	root := loopArchive
	if strings.HasPrefix(list, "build:") {
		list = strings.TrimPrefix(list, "build:")
		root = loopRoot
	}
	arms := selectedLoops(t, list)
	type prompt struct {
		ID   string
		Pair railPair
	}
	data := struct {
		Arms                                                       []string
		Summary, Diff, Diagnosis, Language, Decisions, Cost, Flips [][]string
		Examples                                                   []prompt
		Scores                                                     map[string][][2]float64
		Stories, Generated                                         map[string]map[string]string
		Training                                                   map[string][][]string
	}{
		Summary:   fitCSV(t, root+"summary.csv"),
		Diff:      fitCSV(t, root+"diff.csv"),
		Flips:     fitCSV(t, root+"flips.csv"),
		Diagnosis: fitCSV(t, root+"diagnosis.csv"),
		Language:  fitCSV(t, root+"language.csv"), Decisions: fitCSV(t, root+"decision.csv"),
		Scores: map[string][][2]float64{}, Stories: map[string]map[string]string{}, Generated: map[string]map[string]string{}, Training: map[string][][]string{},
	}
	if _, e := os.Stat(root + "cost.csv"); e == nil {
		data.Cost = fitCSV(t, root+"cost.csv")
	}
	rows := loopProbes()
	for _, p := range rows {
		data.Examples = append(data.Examples, prompt{p.id(), p})
	}
	for _, a := range arms {
		name := a.name
		data.Arms = append(data.Arms, name)
		s := readRail(t, root+name+"-scores.csv", len(rows))
		for _, r := range rows {
			v, ok := s[r.id()]
			if !ok {
				t.Fatal(r)
			}
			data.Scores[name] = append(data.Scores[name], [2]float64{v.Bits[0][1] - v.Bits[0][0], v.Bits[1][0] - v.Bits[1][1]})
		}
		for _, r := range fitCSV(t, root+name+"-free.csv") {
			k := r[1] + "_" + r[2] + "_" + r[3]
			bucket := data.Generated
			if r[1] == "story" {
				k = r[4] + "　seed " + r[3]
				bucket = data.Stories
			}
			if bucket[k] == nil {
				bucket[k] = map[string]string{}
			}
			if bucket[k][name] != "" {
				t.Fatal("duplication", name, k)
			}
			bucket[k][name] = r[5]
		}
		if a.seed > 0 && a.name == loopKey(a.trained, a.seed) {
			path := root + name + ".csv"
			if name == "W1-42" {
				path = fitArchive + "D.csv"
			}
			data.Training[name] = fitCSV(t, path)
		}
	}
	if len(data.Stories) != 8 || len(data.Generated) != 128 || len(data.Arms) != len(data.Decisions) {
		t.Fatal("incomplete archive")
	}
	var out strings.Builder
	if e := template.Must(template.New("viewer").Parse(loopHTML)).Execute(&out, data); e != nil {
		t.Fatal(e)
	}
	if e := os.MkdirAll(loopRoot, 0755); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(loopRoot+"report.html", []byte(out.String()), 0644); e != nil {
		t.Fatal(e)
	}
}
