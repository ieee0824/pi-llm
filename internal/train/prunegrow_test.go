package train

import (
	"crypto/sha256"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
)

const pgRoot = "build/prune-grow/"

func pgCodec(t *testing.T) pixelCodec {
	t.Helper()
	b, e := os.ReadFile("build/long-ja/final/alphabet.txt")
	if e != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != "aa5ac71de67815297c37f309adb1808f1fd3900eea101447fb08ba350543f36b" {
		t.Fatal("expected the original 4096-character Pixel A alphabet", e)
	}
	c := codec("A", string(b))
	c.Loop, c.QueryLoRA = "W2", queryValue
	return c
}

func pgInit(c pixelCodec, seed, f int) *model {
	m := c.model(seed, 96, f)
	m.attachQuery(c.QueryLoRA, seed)
	if m.count() != 538692+1440*f || m.count() > 1000000 {
		panic("model budget")
	}
	return m
}

// One score per channel per physical layer. For a tied channel gate s,
// at s=1 the chain rule gives dL/ds = dot(Wdown[:,h], dL/dWdown[:,h]).
// The adjoint has already accumulated both passes. Take absolute values
// BEFORE averaging batches to avoid cancellation between different batches.
type pgScores [5][]float64

func pgNewScores(f int) pgScores {
	var x pgScores
	for i := range x {
		x[i] = make([]float64, f)
	}
	return x
}

func (x pgScores) add(m *model, weight float64) {
	for l, b := range m.blocks {
		for j := range m.f {
			var total float64
			for i := range m.d {
				k := i*m.f + j
				total += float64(b.down.x[k]) * float64(b.down.g[k])
			}
			if !finite(total) {
				panic("nonfinite channel sensitivity")
			}
			x[l][j] += math.Abs(total) * weight
		}
	}
}

type pgIndices [5][]int

// Lower ranks are removed first. Preserve the original summation order for
// survivors, including in the random control.
func (x pgScores) rank(randomSeed int) pgIndices {
	var result pgIndices
	rng := rand.New(rand.NewPCG(uint64(randomSeed), 524))
	for l, v := range x {
		a := make([]int, len(v))
		for i := range a {
			a[i] = i
		}
		if randomSeed != 0 {
			rng.Shuffle(len(a), func(i, j int) { a[i], a[j] = a[j], a[i] })
		} else {
			slices.SortStableFunc(a, func(i, j int) int {
				if v[i] < v[j] {
					return -1
				}
				if v[i] > v[j] {
					return 1
				}
				return 0
			})
		}
		result[l] = a
	}
	return result
}
func (x pgIndices) keep(drop int) pgIndices {
	var result pgIndices
	for l, row := range x {
		result[l] = slices.Clone(row[drop:])
		slices.Sort(result[l])
	}
	return result
}

func pgResize(o *optimizer, keep pgIndices, width, seed int) *optimizer {
	old := o.m
	s := old.shape
	s.f = width
	if old.kind != "wm" || old.depth != len(keep) || width < 1 {
		panic("bad resize")
	}
	m := newModel(s, seed)
	if old.query != "" {
		m.attachQuery(old.query, seed)
	}
	next := newOptimizer(m)
	next.step = o.step
	retained := min(old.f, width)
	for _, row := range keep {
		if len(row) != retained {
			panic("wrong survivor count")
		}
		for j, k := range row {
			if k < 0 || k >= old.f || (j > 0 && row[j-1] >= k) {
				panic("bad survivor order")
			}
		}
	}
	for _, k := range old.names {
		// Changing width never touches the embedding, attention, router,
		// normalizations, boundaries or second-pass-only adapters.
		var row []int
		down := strings.HasSuffix(k, ".down.weight")
		if down || strings.HasSuffix(k, ".up.weight") || strings.HasSuffix(k, ".gate.weight") {
			var l int
			if n, e := fmt.Sscanf(k, "layers.%d.", &l); n != 1 || e != nil {
				panic(k)
			}
			row = keep[l]
		}
		move := func(to, from []float32) {
			switch {
			case row == nil:
				if len(to) != len(from) {
					panic(k)
				}
				copy(to, from)
			case down:
				clear(to)
				for i := range old.d {
					for j, src := range row {
						to[i*width+j] = from[i*old.f+src]
					}
				}
			default:
				for j, src := range row {
					copy(to[j*old.d:(j+1)*old.d], from[src*old.d:(src+1)*old.d])
				}
			}
		}
		move(m.w[k].x, old.w[k].x)
		move(next.first[k], o.first[k])
		move(next.second[k], o.second[k])
	}
	if m.count() != old.count()+15*m.d*(width-old.f) {
		panic("FFN parameter count")
	}
	return next
}

func pgGrow(o *optimizer, f, seed int) *optimizer {
	if f <= o.m.f {
		panic("width did not increase")
	}
	return pgResize(o, pgNewScores(o.m.f).rank(0), f, seed)
}

func TestPruneGrowRemap(t *testing.T) {
	c := codec("A", "父が兄に本を渡した。")
	c.Loop, c.QueryLoRA = "W2", queryValue
	a := c.model(99, 16, 24)
	a.attachQuery(queryValue, 77)
	o := newOptimizer(a)
	seq := c.encode(c.Alphabet)
	for range 3 {
		a.clear()
		cpu := c.reference(a, seq)
		mustWiki(o.update(cpu.n, o.step, .0007, true))
	}
	a.clear()
	c.reference(a, seq)
	x := pgNewScores(24)
	x.add(a, 1)
	ranks := x.rank(0)
	for l, order := range ranks {
		if x[l][order[0]] >= x[l][order[23]] {
			t.Fatal("ranking")
		}
		for j := 1; j < len(order); j++ {
			if x[l][order[j]] < x[l][order[j-1]] {
				t.Fatal("unsorted")
			}
		}
	}
	// Pruning each layer differently must match explicitly setting the
	// corresponding contribution in the original model to zero.
	keep := ranks.keep(7)
	slim := pgResize(o, keep, 17, 300)
	wide := pgGrow(slim, 32, 400)
	if o.step != wide.step || slim.step != o.step || wide.m.query != a.query {
		t.Fatal("state")
	}
	for l := range keep {
		for _, k := range []string{"gate", "up", "down"} {
			key := fmt.Sprintf("layers.%d.%s.weight", l, k)
			for _, pair := range [][2][]float32{{a.w[key].x, wide.m.w[key].x}, {o.first[key], wide.first[key]}, {o.second[key], wide.second[key]}} {
				for j, h := range keep[l] {
					for i := range a.d {
						p, q := h*a.d+i, j*a.d+i
						if k == "down" {
							p, q = i*24+h, i*32+j
						}
						if pair[0][p] != pair[1][q] {
							t.Fatal(key, h, i)
						}
					}
				}
			}
			for j := 17; j < 32; j++ {
				for i := range a.d {
					p := j*a.d + i
					if k == "down" {
						p = i*32 + j
						if wide.m.w[key].x[p] != 0 {
							t.Fatal("down initialization")
						}
					}
					if wide.first[key][p] != 0 || wide.second[key][p] != 0 {
						t.Fatal("new moments")
					}
				}
			}
		}
		for _, h := range ranks[l][:7] {
			for i := range a.d {
				a.blocks[l].down.x[i*24+h] = 0
			}
		}
	}
	for _, k := range a.names {
		if len(a.w[k].x) == len(wide.m.w[k].x) &&
			(!slices.Equal(a.w[k].x, wide.m.w[k].x) || !slices.Equal(o.first[k], wide.first[k]) || !slices.Equal(o.second[k], wide.second[k])) {
			t.Fatal("shared tensor", k)
		}
	}
	for _, m := range []*model{slim.m, wide.m} {
		if d, n := growthDiff(c, a, m, c.Alphabet); d != 0 || n != 0 {
			t.Fatal("function changed", d, n)
		}
	}
	for it := range 2 {
		m := wide.m
		m.clear()
		r := c.reference(m, seq)
		for _, b := range m.blocks {
			grew := func(v []float32) bool { return slices.ContainsFunc(v, func(x float32) bool { return x != 0 }) }
			if !grew(b.down.g[17:32]) || grew(b.gate.g[17*m.d:]) != (it > 0) || grew(b.up.g[17*m.d:]) != (it > 0) {
				t.Fatal("new channel gradient path", it)
			}
		}
		mustWiki(wide.update(r.n, wide.step, .0007, true))
	}
	if d, _ := growthDiff(c, slim.m, wide.m, c.Alphabet); d <= 0 {
		t.Fatal("no training after growth")
	}
}
