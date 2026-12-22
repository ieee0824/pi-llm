//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"math"
	"os"
	"slices"
	"testing"
)

func TestRecallWeightRules(t *testing.T) {
	z := ncTrend{}
	a, b := ncTrend{mean: -.005, down: 2}, ncTrend{mean: -.01, down: 2}
	check := func(n int, x, y ncTrend, wantA, wantB string, ok bool) {
		t.Helper()
		p, q, _, got := awDecide(n, x, y, z, ncTrend{mean: .04}, ncTrend{mean: -.1}, ncTrend{mean: 2}, ncTrend{mean: 2})
		if p != wantA || q != wantB || got != ok {
			t.Fatal(p, q, got)
		}
	}
	check(3, a, b, "support", "support", true)
	check(2, a, b, "pending", "pending", false)
	check(3, ncTrend{mean: .005, up: 2}, b, "against", "support", false)
	for j := range 5 {
		var x [5]ncTrend
		x[j].mean = []float64{1e-7, .040001, -.100001, 2.001, 2.001}[j]
		_, _, safe, ok := awDecide(3, a, b, x[0], x[1], x[2], x[3], x[4])
		if safe || ok {
			t.Fatal("guard", j)
		}
	}
}
func TestRecallWeightGradient(t *testing.T) {
	samples := []awPoint{
		{recallFeatures{2, .2, .7, .1, .8, .25}, .08, .8},
		{recallFeatures{3, .22, .27, .3, .5, .19}, .2, 0},
		{recallFeatures{1, .5, .7, .6, .1, .23}, .1, .18},
	}
	w := recallWeights{-.6, .04, -.2, .09, -.22, .4, .5}
	_, g := awObjective(samples, w)
	worst := 0.
	for j := range g {
		a, b := w, w
		a[j] += 1e-5
		b[j] -= 1e-5
		u, _ := awObjective(samples, a)
		v, _ := awObjective(samples, b)
		worst = max(worst, math.Abs(g[j]-(u-v)/2e-5))
	}
	if !(worst < 1e-8) {
		t.Fatal("gradient", worst)
	}
	// 0.25+0.5*a vs 0.5-0.5*a => equal log slopes at a=0.25.
	rows := []awPoint{{p: .25, q: .75}, {p: .5, q: 0}}
	if math.Abs(awConstant(rows)-.25) > 1e-10 || awConstant(rows[:1]) != .5 || awConstant(rows[1:]) != 0 {
		t.Fatal("constant optimizer")
	}
	trained := awLearn(rows)
	if math.Abs(trained.amount(recallFeatures{})-.25) > 1e-5 {
		t.Fatal("folded weights", trained)
	}
	fmt.Println("max absolute gradient error", worst)
}
func TestRecallWeightParity(t *testing.T) {
	if os.Getenv("AW_PARITY") != "1" {
		t.Skip("AW_PARITY=1")
	}
	t.Chdir("../..")
	m, c, w := ncWeights(t, "New", 42)
	dev := ncRows(t, c, "dev")
	var train [][]symbol
	for _, i := range []int{0, 1, 64, 65} {
		train = append(train, dev[i][:64])
	}
	f := awTrain(m, c, train, "development", w)
	for _, i := range []int{2, 66} {
		row := dev[i][:64]
		for k, a := range []float64{0, .06} {
			r, e := produceRecall(m, c, pgText(c, row[:32]), 64, a, 12, false)
			y, _ := awFree(m, c, row[:32], f, k)
			if e != nil || r != y {
				t.Fatal("Raw or Key output", i, k, e)
			}
		}
		scores := awTeacher(m, c, row, f)
		d := decoder(m, c)
		h, mem := recallStart(d, row[:32])
		tr := &tape{eval: true}
		var predicted [4]int
		var bits [4]float64
		for ix, id := range row[32:] {
			logits := tr.linear(m.emb, h).x[256:]
			z, e := newRecallPair(logits, h.x, mem)
			mustWiki(e)
			for k, lam := range f.amounts(z.x) {
				y, e := recallDistribution(logits, h.x, mem, lam, 12)
				mustWiki(e)
				top := slices.Index(y, slices.Max(y))
				if top != z.best(lam) {
					t.Fatal("top", i, k)
				}
				prob := y[id[0]-256]
				bits[k] -= math.Log2(prob)
				predicted[k] += qBool(top == id[0]-256)
			}
			if ix < 31 {
				h = d.push(id)
			}
		}
		for j, v := range scores {
			if math.Abs(v[0].Bits-bits[j]) > 1e-8 || v[0].Hits != predicted[j] {
				t.Fatal("teacher", i, j)
			}
		}
	}
	fmt.Printf("dev: %d fit points, all four distributions matched, Raw and Key continuations matched on both sources\n", f.Count)
}
