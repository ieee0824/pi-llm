package train

import (
	_ "embed"
	"html/template"
	"math"
	"os"
	"strings"
	"testing"
)

//go:embed testdata/railnames.html
var namesTemplate string

type namesExample struct{ P, A [4]string }
type namesPrediction struct {
	Out  string     `json:"o"`
	Bits [2]float64 `json:"b"`
	Win  int        `json:"w"`
}
type namesPageStats struct {
	N, First, Name, Exact, Four, Choice, ReverseRole, Hybrid, Known int
	ChoiceOnly, ChoiceFour, Second                                  int
	Either                                                          float64
	Pass                                                            bool
}
type namesPage struct {
	Dev, Reserved bool
	Runs, Kinds   []string
	Q             map[string][]namesExample
	Scores        map[string]map[string][][4]namesPrediction
	Stats         map[string]map[string]namesPageStats
	Trace         map[string][][]string
	Reserve       *namesPage                       `json:",omitempty"`
	Prose         map[string]map[string][2]float64 `json:",omitempty"`
}

func namesPageData(t *testing.T, root, textRoot, part string, runs []string) *namesPage {
	t.Helper()
	page := &namesPage{Dev: part == "dev", Reserved: part == "reserve", Runs: runs, Kinds: namesKinds,
		Q: map[string][]namesExample{}, Scores: map[string]map[string][][4]namesPrediction{}, Stats: map[string]map[string]namesPageStats{}, Trace: map[string][][]string{}}
	data := namesPairs()
	for _, k := range namesKinds {
		for _, r := range data.groups(part, k) {
			var q namesExample
			for j := range 4 {
				q.P[j], q.A[j] = r.prompt(j), r.answer(j)
			}
			page.Q[k] = append(page.Q[k], q)
		}
	}
	for _, key := range runs {
		plan, _, _ := strings.Cut(key, "-")
		src := root
		if page.Reserved || plan == "Wiki" || plan == "Book" {
			src = namesScoreRoot(textRoot, plan, part)
		}
		raw := namesRead(t, src, key, part, data)
		page.Scores[key] = map[string][][4]namesPrediction{}
		page.Stats[key] = map[string]namesPageStats{}
		for _, k := range namesKinds {
			s := namesCount(data.groups(part, k), raw[k])
			page.Stats[key][k] = namesPageStats{
				N: s.n, First: s.first, Name: s.full, Exact: s.exact, Four: s.four,
				Choice: s.choice, ReverseRole: s.opposite, Hybrid: s.hybrid, Known: s.familiar,
				ChoiceOnly: s.choice - s.choiceAndExact, ChoiceFour: s.choiceFour, Second: s.teacher,
				Either: s.goldMass + s.otherMass, Pass: s.pass(),
			}
			for _, g := range raw[k] {
				var out [4]namesPrediction
				for j, p := range g {
					out[j] = namesPrediction{p.out, [2]float64{math.Round((p.gold[0]+p.gold[1])*10000) / 10000, math.Round((p.alt[0]+p.alt[1])*10000) / 10000}, qBool(p.margin() > 0) - qBool(p.margin() < 0)}
				}
				page.Scores[key][k] = append(page.Scores[key][k], out)
			}
		}
		name, step, hasStep := strings.Cut(key, "@")
		if plan == "Full" || plan == "Mask" || plan == "Long" {
			curve := fitCSV(t, root+name+"-dev.csv")
			if plan == "Long" {
				curve = append(fitCSV(t, root+strings.Replace(name, "Long-", "Full-", 1)+"-dev.csv"), curve...)
			}
			for _, r := range curve {
				if !hasStep || qInt(r[1]) <= qInt(step) {
					page.Trace[key] = append(page.Trace[key], r)
				}
			}
		}
	}
	return page
}

// Both final splits and the language-model comparison are self-contained.
// A development preview has a different title, input set and output path.
func TestRailNamesReport(t *testing.T) {
	t.Chdir("../..")
	flag := os.Getenv("RN_REPORT")
	root, textRoot, file := namesArchive, namesTextArchive, "report.html"
	if flag == "build" {
		root, textRoot = namesRoot, namesTextRoot
	}
	var page *namesPage
	if list, ok := strings.CutPrefix(flag, "dev:"); ok {
		file = "preview.html"
		page = namesPageData(t, namesRoot, namesTextRoot, "dev", strings.Split(list, ","))
	} else {
		var test, reserve []string
		for _, arm := range namesPlans {
			test = append(test, qRuns(arm)...)
		}
		for _, arm := range namesMixPlans {
			reserve = append(reserve, qRuns(arm)...)
			if arm == "Wiki" || arm == "Book" {
				test = append(test, qRuns(arm)...)
			}
		}
		page = namesPageData(t, root, textRoot, "test", test)
		page.Reserve = namesPageData(t, root, textRoot, "reserve", reserve)
		page.Prose = map[string]map[string][2]float64{}
		for _, r := range fitCSV(t, textRoot+"prose-overview.csv") {
			if page.Prose[r[0]] == nil {
				page.Prose[r[0]] = map[string][2]float64{}
			}
			page.Prose[r[0]][r[1]] = [2]float64{qFloat(r[4]), qFloat(r[8])}
		}
		for _, key := range []string{"Base", "Full", "Long", "Book", "Wiki"} {
			if len(page.Prose[key]) != 2 {
				t.Fatal("missing natural-text comparison", key)
			}
		}
	}
	var out strings.Builder
	tmpl, err := template.New("names").Parse(namesTemplate)
	if err != nil {
		t.Fatal(err)
	}
	if err = tmpl.Execute(&out, page); err != nil {
		t.Fatal(err)
	}
	mustWiki(os.MkdirAll(namesRoot, 0755))
	mustWiki(os.WriteFile(namesRoot+file, []byte(out.String()), 0644))
}
