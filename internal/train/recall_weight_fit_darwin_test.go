//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"math"
	"os"
	"slices"
	"testing"
	"time"
)

type awPoint struct {
	x    recallFeatures
	p, q float64
}
type awFit struct {
	Name, Weight, Input string
	Count               int
	Fixed               float64
	Switch              recallWeights
	TrainBits           [4]float64
}

// After each prediction only the gold prefix is advanced. None of these
// pushes feed the reference text into the fixed memory.
func awDecode(m *model, c pixelCodec, a []symbol, step func(int, int, recallPair)) {
	d := decoder(m, c)
	h, mem := recallStart(d, a[:ncPrefix])
	if len(mem) != 31 || len(a) != ncPrefix+ncTail {
		panic("alignment")
	}
	tr := &tape{eval: true}
	for k, z := range a[ncPrefix:] {
		pair, err := newRecallPair(tr.linear(m.emb, h).x[256:], h.x, mem)
		mustWiki(err)
		step(k, z[0]-256, pair)
		if k+1 < ncTail {
			h = d.push(z)
		}
	}
}

func awConstant(rows []awPoint) float64 {
	// The derivative is increasing on [0,1/2], including boundary optima.
	slope := func(w float64) float64 {
		var s float64
		for _, v := range rows {
			s += (v.p - v.q) / ((1-w)*v.p + w*v.q)
		}
		return s
	}
	if slope(0) >= 0 {
		return 0
	}
	if slope(.5) <= 0 {
		return .5
	}
	lo, hi := 0., .5
	for range 60 {
		mid := .5 * (lo + hi)
		if slope(mid) > 0 {
			hi = mid
		} else {
			lo = mid
		}
	}
	return .5 * (lo + hi)
}

func awObjective(rows []awPoint, w recallWeights) (float64, recallWeights) {
	var loss float64
	var grad recallWeights
	for _, v := range rows {
		a := w.amount(v.x)
		prob := (1-a)*v.p + a*v.q
		if !(prob > 0 && prob <= 1+1e-9) {
			panic("invalid mixture")
		}
		loss -= math.Log(prob)
		g := a * (1 - 2*a) * (v.p - v.q) / prob
		grad[0] += g
		for j, x := range v.x {
			grad[j+1] += x * g
		}
	}
	n := float64(len(rows))
	loss /= n
	for j := range w {
		grad[j] /= n
		if j > 0 {
			loss += 1e-4 * w[j] * w[j]
			grad[j] += 2e-4 * w[j]
		}
	}
	return loss, grad
}

func awLearn(raw []awPoint) recallWeights {
	rows := slices.Clone(raw)
	var avg, sd recallFeatures
	n := float64(len(rows))
	for _, v := range rows {
		for j, a := range v.x {
			avg[j] += a / n
		}
	}
	for _, v := range rows {
		for j, a := range v.x {
			d := a - avg[j]
			sd[j] += d * d / n
		}
	}
	for j, a := range sd {
		sd[j] = max(1e-6, math.Sqrt(a))
	}
	for i := range rows {
		for j, x := range rows[i].x {
			rows[i].x[j] = (x - avg[j]) / sd[j]
		}
	}
	w := recallWeights{math.Log(.06 / .44)}
	var first, second recallWeights
	for k := 1; k <= 512; k++ {
		_, grad := awObjective(rows, w)
		d1, d2 := 1-math.Pow(.9, float64(k)), 1-math.Pow(.999, float64(k))
		for i, g := range grad {
			first[i] = .9*first[i] + .1*g
			second[i] = .999*second[i] + .001*g*g
			w[i] -= .03 * (first[i] / d1) / (math.Sqrt(second[i]/d2) + 1e-8)
		}
	}
	frozen := w
	for j, a := range avg {
		frozen[j+1] = w[j+1] / sd[j]
		frozen[0] -= frozen[j+1] * a
	}
	for i, v := range raw {
		if diff := math.Abs(w.amount(rows[i].x) - frozen.amount(v.x)); !(diff < 1e-9) {
			panic("folded intercept")
		}
	}
	return frozen
}

func (f awFit) amounts(x recallFeatures) [4]float64 {
	return [4]float64{0, .06, f.Fixed, f.Switch.amount(x)}
}
func awTrain(m *model, c pixelCodec, train [][]symbol, name, weight string) awFit {
	rows := make([]awPoint, len(train)*ncTail)
	pgParallel(len(train), func(i int) {
		awDecode(m, c, train[i], func(j, id int, z recallPair) {
			rows[i*ncTail+j] = awPoint{z.x, z.p[id], z.q[id]}
		})
	})
	f := awFit{Name: name, Weight: weight, Input: awInput, Count: len(rows), Fixed: awConstant(rows), Switch: awLearn(rows)}
	for _, v := range rows {
		for k, a := range f.amounts(v.x) {
			f.TrainBits[k] -= math.Log2((1-a)*v.p + a*v.q)
		}
	}
	if f.TrainBits[2] > min(f.TrainBits[0], f.TrainBits[1])+1e-8 {
		panic("constant mixing was not minimized")
	}
	return f
}
func awModels(t *testing.T, env string, fn func(string, *model, pixelCodec, string)) {
	val := os.Getenv(env)
	if val == "" {
		t.Skip(env + "=42,77,123")
	}
	base := os.Getenv("AW_BASE")
	if base != "New" && base != "Calm" {
		t.Fatal("expected AW_BASE=New or Calm")
	}
	t.Chdir("../..")
	for _, seed := range ulSeed(val) {
		m, c, hash := ncWeights(t, base, seed)
		if m.count()+len(recallWeights{}) != 999499 {
			t.Fatal("unexpected shape")
		}
		fn(pgName(base, seed), m, c, hash)
	}
}
func awReadFit(t *testing.T, root, name, hash string) awFit {
	var f awFit
	pgJSON(root+name+"-fit.json", &f)
	if f.Name != name || f.Input != awInput || len(f.Weight) != 64 || f.Weight != hash || f.Count != awTrainN*2*ncTail || !(f.Fixed >= 0 && f.Fixed <= .5) {
		t.Fatal("fit metadata", name)
	}
	for _, v := range f.Switch {
		if !finite(v) {
			t.Fatal("nonfinite coefficient")
		}
	}
	return f
}
func TestRecallWeightFit(t *testing.T) {
	awModels(t, "AW_FIT", func(name string, m *model, c pixelCodec, w string) {
		train := awLoad(t, c, "train")
		file := awRoot + name + "-fit.json"
		if _, e := os.Stat(file); e == nil {
			awReadFit(t, awRoot, name, w)
			fmt.Println("checked", name)
			return
		} else if !os.IsNotExist(e) {
			t.Fatal(e)
		}
		start := time.Now()
		f := awTrain(m, c, train, name, w)
		mustWiki(saveJSON(file, f))
		if awReadFit(t, awRoot, name, w) != f {
			t.Fatal("save")
		}
		fmt.Printf("%s %s count=%d fixed=%.5f weights=%v train-bits=%v %.1fs\n", time.Now().Format(time.RFC3339), name, f.Count, f.Fixed, f.Switch, f.TrainBits, time.Since(start).Seconds())
	})
}
