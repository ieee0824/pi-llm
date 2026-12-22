package train

import (
	"crypto/sha256"
	_ "embed"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"strings"
	"testing"
)

//go:embed testdata/yamanote.html
var railPage string

// The interactive report and labelled materials can be rebuilt offline
// without Metal or the model from the checked-in measurements.
func TestYamanoteReport(t *testing.T) {
	if os.Getenv("YAMANOTE") != "report" {
		t.Skip("YAMANOTE=report")
	}
	t.Chdir("../..")
	const dir = "build/yamanote/"
	if e := os.MkdirAll(dir, 0755); e != nil {
		t.Fatal(e)
	}
	type example struct {
		railPair
		railScore
		Samples [2][]string
	}
	all := make(map[string]*example)
	for _, set := range []struct {
		name, raw string
		rows      []railPair
	}{
		{"pairs", "scores", railPairs()}, {"questions", "questions", railQuestions()},
	} {
		scores := readRail(t, railArtifact+set.raw+".csv", len(set.rows))
		var corpus strings.Builder
		for _, row := range set.rows {
			b, e := json.Marshal(row)
			if e != nil {
				t.Fatal(e)
			}
			corpus.Write(b)
			corpus.WriteByte('\n')
			score, ok := scores[row.id()]
			if !ok || all[row.id()] != nil {
				t.Fatal(row.id())
			}
			all[row.id()] = &example{railPair: row, railScore: score}
		}
		expected := map[string]string{
			"pairs":     "d67ef83a19c675a3fa5e6b45c83e466cf84f6e19db8baf763588a8233414e14f",
			"questions": "22597954669c8279d8bf798f6b7483247c76ece4d40a5b98e274201b08434f59",
		}
		if fmt.Sprintf("%x", sha256.Sum256([]byte(corpus.String()))) != expected[set.name] {
			t.Fatal("material differs from scored examples", set.name)
		}
		if e := os.WriteFile(dir+set.name+".jsonl", []byte(corpus.String()), 0644); e != nil {
			t.Fatal(e)
		}
	}
	b, e := os.ReadFile(railArtifact + "free.csv")
	if e != nil {
		t.Fatal(e)
	}
	lines, e := csv.NewReader(strings.NewReader(string(b))).ReadAll()
	if e != nil {
		t.Fatal(e)
	}
	for _, line := range lines[1:] {
		row := all[line[0]]
		i := strings.Index("AB", line[1])
		row.Samples[i] = append(row.Samples[i], "seed "+line[2]+"　"+line[3])
	}
	var out strings.Builder
	if e := template.Must(template.New("rail").Parse(railPage)).Execute(&out, all); e != nil {
		t.Fatal(e)
	}
	if strings.Contains(out.String(), "ZgotmplZ") {
		t.Fatal("template escape")
	}
	if e := os.WriteFile(dir+"report.html", []byte(out.String()), 0644); e != nil {
		t.Fatal(e)
	}
}
