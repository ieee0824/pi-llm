package replay

import (
	"math"
	"slices"
	"testing"
)

func TestReports(t *testing.T) {
	t.Chdir("../..")
	p := loadReport()
	p.context()
	p.paired()
	p.hardware()
	p.boxes()
	p.swaps()
	p.kin(nil)
	p.diary(nil)
	groups := p.groups()
	if len(groups) != 2615 || len(p.Records) != 5533 {
		t.Fatalf("incomplete replay: %d groups, %d rows", len(groups), len(p.Records))
	}
	want := map[string]float64{
		"paired/正解率/128区間/差の下限":             0.5456349206349207,
		"paired/正解率/128区間/差の上限":             1.438492063492064,
		"mix4/正解率/異種/B":                     100. * 798 / 2592,
		"phrase/全文/960問/time_shift_reverse": 100. * 910 / 960,
	}
	for _, g := range groups {
		k := g.Experiment + "/" + g.Metric + "/" + g.Condition + "/" + g.Model
		if v, ok := want[k]; ok {
			if math.Abs(g.Mean-v) > 1e-8 {
				t.Errorf("%s: %v != %v", k, g.Mean, v)
			}
			delete(want, k)
		}
	}
	if len(want) > 0 {
		t.Fatal(want)
	}
}
func TestChangedPrediction(t *testing.T) {
	t.Chdir("../..")
	p := loadReport()
	p.raw["multi/direct_tf_41"] = []byte("{}")
	var err error
	func() { defer guard(&err); p.swaps() }()
	if err == nil {
		t.Fatal("accepted incomplete predictions")
	}
}
func TestSameWorld(t *testing.T) {
	t.Chdir("../..")
	examples := lines[struct {
		N, K int
		IDs  []int
	}]("ja/multi/examples.jsonl")
	grid := map[[2]int][]world{}
	index := map[[2]int]int{}
	for _, x := range examples {
		k := [2]int{x.N, x.K}
		if grid[k] == nil {
			grid[k] = worlds(x.N, x.K)
		}
		i := index[k]
		index[k]++
		w := grid[k][i/x.N]
		q := w.people[i%x.N]
		var ids []int
		for j, p := range w.people {
			ids = append(ids, p, w.colors[j])
		}
		for _, s := range w.swaps {
			ids = append(ids, s[0], s[1])
		}
		ids = append(ids, 18, q, w.final[q])
		if !slices.Equal(ids, x.IDs) {
			t.Fatalf("case %v/%d %v != %v", k, i, ids, x.IDs)
		}
	}
}
