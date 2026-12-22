//go:build darwin && cgo && metal && pixelsampler

package train

import (
	_ "embed"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
)

//go:embed testdata/replearn.metal
var ulMetal string

const (
	ulClean  = 6
	ulNeg    = 4
	ulWeight = 0.05 * ulClean * pgLength / ulNeg
)

// Only change the library compiled for this test's device. The normal
// label format and shader remain in use for the CLI and all other tests.
func ulDevice(t *testing.T) *metalDevice {
	orig := shaders
	defer func() { shaders = orig }()
	const marker = "    if(target<0) return;"
	if strings.Count(orig, marker) != 1 {
		t.Fatal("loss kernel changed")
	}
	block := strings.ReplaceAll(ulMetal, "UL_WEIGHT", fmt.Sprintf("%.8ff", float64(ulWeight)))
	shaders = strings.Replace(orig, marker, block+"\n"+marker, 1)
	return loopDevice(t)
}

type ulNegative struct {
	Input, Labels []symbol
}

// Offsets refer to the two generated characters being discouraged,
// including the first 16 input characters in the numbering.
func ulMark(input []symbol, first, second int) ulNegative {
	if first < 1 || second <= first || second >= len(input) {
		panic("bad penalty positions")
	}
	tags := make([]symbol, len(input))
	for i := range tags {
		tags[i] = absent
	}
	for _, i := range []int{first, second} {
		if x := input[i][0]; x < 256 || x >= 4352 {
			panic("bad token")
		} else {
			tags[i][0] = -2 - x
		}
	}
	return ulNegative{input, tags}
}

func ulBatch(g *metalDevice, m *model, c pixelCodec, clean [][]symbol, extra []ulNegative) (metrics, metrics) {
	if len(clean) != ulClean || (len(extra) != 0 && len(extra) != ulNeg/2) {
		panic("label balance")
	}
	inputs, targets := slices.Clone(clean), slices.Clone(clean)
	for _, r := range extra {
		inputs = append(inputs, r.Input)
		targets = append(targets, r.Labels)
	}
	good, err := g.pixelTargets(m, c, inputs, targets, nil, true)
	mustWiki(err)
	var neg metrics
	for i := len(clean) * g.length; i < g.rows; i++ {
		if g.mem[g.labels+i] < -1.5 {
			neg.n++
			neg.loss += float64(g.mem[g.losses+i]) / ulWeight
		}
	}
	if neg.n != len(extra)*2 || !finite(neg.loss) || neg.loss < 0 {
		panic("invalid penalty count or loss")
	}
	return good, neg
}

// Independent reference. Compute the gradient from a standard
// cross-entropy and the scalar chain rule, not the Metal expression.
func ulReference(m *model, c pixelCodec, clean [][]symbol, neg []ulNegative) (metrics, metrics) {
	m.clear()
	var normal, ul metrics
	for _, s := range clean {
		r := c.reference(m, s)
		normal.loss += r.loss
		normal.n += r.n
		normal.hits += r.hits
	}
	for _, r := range neg {
		var tape tape
		x := make([]vec, len(r.Input)-1)
		for i := range x {
			x[i] = c.input(m, &tape, r.Input[i])
		}
		for pass := range c.Loop.passes() {
			x = m.runCyclic(&tape, x, 0, c.Loop, pass)
		}
		for j, v := range x {
			id := -2 - r.Labels[j+1][0]
			if id < 0 {
				continue
			}
			z := tape.linear(m.emb, tape.norm(m.final, v))
			loss, _ := crossEntropy(z, id)
			p := math.Exp(-loss)
			for k := range z.g {
				z.g[k] *= float32(-ulWeight * p / (1 - p))
			}
			ul.loss -= math.Log1p(-p)
			ul.n++
		}
		tape.back()
	}
	return normal, ul
}

func TestRepLearnLoss(t *testing.T) {
	if os.Getenv("LEARN_CHECK") != "1" {
		t.Skip("LEARN_CHECK=1")
	}
	t.Chdir("../..")
	c, g := pgCodec(t), ulDevice(t)
	rng := rand.New(rand.NewPCG(912, 37))
	random := func(n int) []symbol {
		a := make([]symbol, n)
		for i := range a {
			a[i] = symbol{256 + rng.IntN(4096), -1, -1, -1}
		}
		return a
	}
	for _, n := range []int{9, 65} {
		clean := make([][]symbol, ulClean)
		for i := range clean {
			clean[i] = random(n)
		}
		// Include repeating inputs as well as uniformly random IDs.
		x, y := random(n-1), random(n-1)
		for j := 1; j < len(y); j++ {
			y[j] = y[0]
		}
		neg := []ulNegative{ulMark(x, 2, n-2), ulMark(y, 1, n-3)}
		a, b := pgInit(c, 773, 320), pgInit(c, 773, 320)
		for _, extra := range [][]ulNegative{nil, neg} {
			plain, penalty := ulReference(a, c, clean, extra)
			gpu, actual := ulBatch(g, b, c, clean, extra)
			diff, grad, _ := compareMetal(t, a, b, plain, gpu)
			if penalty.n != actual.n || math.Abs(penalty.loss-actual.loss) > 0.00002 || !(grad < .0001) {
				t.Fatal("UL", penalty, actual, grad)
			}
			fmt.Printf("length=%d clean=%d negative=%d loss_diff=%.8g ul_cpu=%.10g ul_gpu=%.10g relative_gradient=%.7g\n", n-1, gpu.n, actual.n, diff, penalty.loss, actual.loss, grad)
		}
		op := g.forward[g.inferenceEnd-1]
		v := int(op.args[5])
		if v != 4352 {
			t.Fatal("vocabulary")
		}
		count := 0
		for i := ulClean * g.length; i < g.rows; i++ {
			row := int(op.args[2]) + i*v
			dx := g.mem[row : row+v]
			id := -2 - int(g.mem[g.labels+i])
			if id < 0 {
				for _, a := range dx {
					if a != 0 {
						t.Fatal("label leaked")
					}
				}
				continue
			}
			count++
			sum := 0.
			for j, a := range dx {
				if !finite(float64(a)) || (id == j && a <= 0) || (id != j && a > 0) {
					t.Fatal("wrong sign", i, j, id, a)
				}
				sum += float64(a)
			}
			if math.Abs(sum) > 0.0001 {
				t.Fatal("shift invariance", sum)
			}
		}
		if count != 4 {
			t.Fatal("loss positions", count)
		}
		// For the same six rows, the unchanged path must be identical.
		plain := loopDevice(t)
		ref, err := plain.pixelBatch(a, c, clean, true)
		mustWiki(err)
		got, _ := ulBatch(g, b, c, clean, nil)
		if got != ref {
			t.Fatal("clean loss")
		}
		pgCheckNumbers(t, newOptimizer(a), newOptimizer(b))
	}
}
func TestRepLearnExtreme(t *testing.T) {
	if os.Getenv("LEARN_CHECK") != "1" {
		t.Skip("LEARN_CHECK=1")
	}
	t.Chdir("../..")
	c, g := pgCodec(t), ulDevice(t)
	m := pgInit(c, 586, 320)
	values := []float32{-90, -25, -12, -6, -1, 0, 1, 6, 18, 92}
	mustWiki(g.prepare(m, 1, len(values), 0, c))
	op := g.forward[g.inferenceEnd-1]
	// A loss-only call with known logits checks the saturated limits,
	// independent of what random-weight networks happen to generate.
	g.forward = []instruction{op}
	g.inferenceEnd = 1
	v := int(op.args[5])
	for i, d := range values {
		p := int(op.args[1]) + v*i
		id := i * (v - 1) / (len(values) - 1)
		g.mem[p+id] = d + float32(math.Log(float64(v-1)))
		g.mem[g.labels+i] = float32(-2 - id)
	}
	mustWiki(g.dispatch(m, false))
	for i, d := range values {
		id := i * (v - 1) / (len(values) - 1)
		loss := float64(g.mem[g.losses+i]) / ulWeight
		dx := g.mem[int(op.args[2])+v*i:][:v]
		want := math.Log1p(math.Exp(float64(d)))
		prob := 1 / (1 + math.Exp(-float64(d)))
		if !(math.Abs(loss-want) <= 1e-5 && math.Abs(float64(dx[id])/ulWeight-prob) < .00001) {
			t.Fatalf("delta %g loss %g want %g gradient %g", d, loss, want, dx[id])
		}
		for j, g := range dx {
			if j != id && !(math.Abs(float64(g)/ulWeight+prob/float64(v-1)) < 1e-8) {
				t.Fatalf("delta %g other %d derivative %g", d, j, g)
			}
		}
	}
	t.Log("saturated logits and derivatives", values)
}
