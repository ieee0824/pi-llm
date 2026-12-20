package train

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/ieee0824/pi-llm/internal/replay"
)

// Only two shared scalars are trainable in this phase. Propagate tangents
// for both through each balanced tree, leaving all local logits frozen.
type dual struct{ x, order, scale float64 }

func (a dual) add(b dual) dual { return dual{a.x + b.x, a.order + b.order, a.scale + b.scale} }
func (a dual) mul(b dual) dual {
	return dual{a.x * b.x, a.order*b.x + a.x*b.order, a.scale*b.x + a.x*b.scale}
}

func blend(p, ba, ab dual) dual {
	return ab.add(p.mul(dual{ba.x - ab.x, ba.order - ab.order, ba.scale - ab.scale}))
}

type controls struct{ c, u, v [2]float64 }

func (o *controls) values() (dual, float64) {
	p := 1 / (1 + math.Exp(-4*o.c[0]))
	return dual{p, 4 * p * (1 - p), 0}, math.Exp(o.c[1])
}

func (o *controls) update(g dual, i, n int) {
	for j, v := range []float64{g.order, g.scale} {
		v /= float64(n)
		o.u[j] = .9*o.u[j] + .1*v
		o.v[j] = .999*o.v[j] + .001*v*v
		o.c[j] -= .14 * (o.u[j] / (1 - math.Pow(.9, float64(i)))) / (math.Sqrt(o.v[j]/(1-math.Pow(.999, float64(i)))) + 1e-8)
	}
}

func probabilities(z []float32, scale float64, out []dual) {
	peak := z[0]
	for _, x := range z {
		peak = max(peak, x)
	}
	var sum, mean float64
	for i, x := range z {
		u := float64(x-peak) * scale
		p := math.Exp(u)
		sum += p
		mean += p * u
		out[i] = dual{p, 0, u}
	}
	for i, p := range out {
		out[i].x = p.x / sum
		out[i].scale = out[i].x * (p.scale - mean/sum)
	}
}

type frozen struct {
	m     *model
	cache map[[6]int][]float32
}

func (f frozen) logits(key [6]int, multi bool) []float32 {
	if z := f.cache[key]; z != nil {
		return z
	}
	n, v := 6, 12
	if multi {
		n, v = 4, 24
	}
	t := &tape{eval: true}
	h := f.m.forward(t, key[:n], 3)
	y := t.norm(f.m.final, h[n-1])
	z := t.linear(f.m.emb.part(0, v*8), y).x
	if multi {
		z[23] = dot(y.x[2:], f.m.emb.x[186:192])
	}
	f.cache[key] = z
	return z
}

type fact [3]int

func facts() []fact {
	var fs []fact
	for _, r := range [][5]int{{12, 6, 9, 0, 6}, {13, 0, 9, 9, 12}, {14, 0, 6, 0, 6}} {
		for a := r[1]; a < r[2]; a++ {
			for b := r[3]; b < r[4]; b++ {
				if a != b && !replay.HeldPair(a, b) {
					fs = append(fs, fact{a, b, r[0]})
				}
			}
		}
	}
	return fs
}

func episode(r *replay.Random, fs []fact) ([]fact, int, int, int) {
	for {
		old := fs[r.Below(len(fs))]
		if old[2] == 14 {
			continue
		}
		var pool, others []fact
		for _, f := range fs {
			if f[0] != old[0] {
				others = append(others, f)
			} else if f[2] == old[2] && f[1] != old[1] {
				pool = append(pool, f)
			}
		}
		if len(pool) == 0 {
			continue
		}
		newer := pool[r.Below(len(pool))]
		i, j := r.Below(len(others)), r.Below(len(others))
		for i == j {
			j = r.Below(len(others))
		}
		scene := []fact{old, newer, others[i], others[j]}
		ok := true
		for _, a := range scene {
			for _, b := range scene {
				for _, x := range a[:2] {
					for _, y := range b[:2] {
						if replay.HeldPair(x, y) {
							ok = false
						}
					}
				}
			}
		}
		if !ok {
			continue
		}
		shuffle(scene, r)
		for i := 3; i >= 0; i-- {
			if scene[i][0] == old[0] {
				return scene, old[0], old[2], scene[i][1]
			}
		}
	}
}

// For one-hop supervision only self-transition and target probability matter.
func (f frozen) kin(scene []fact, q, rel, y int, p dual, scale float64) dual {
	var keep, hit [4]dual
	for i, a := range scene {
		var row [12]dual
		probabilities(f.logits([6]int{a[0], a[1], a[2], rel, 18, q}, false), scale, row[:])
		keep[i], hit[i] = row[q], row[y]
	}
	for n := 4; n > 1; n /= 2 {
		for i := 0; i < n; i += 2 {
			hit[i/2] = blend(p, hit[i+1].add(keep[i+1].mul(hit[i])), hit[i].add(keep[i].mul(hit[i+1])))
			keep[i/2] = keep[i].mul(keep[i+1])
		}
	}
	return hit[0]
}

// Color predictions terminate a swap chain. Carry only the supervised color
// and the twelve possible live entity states through the product.
type transitions [12][13]dual

func product(a, b *transitions) transitions {
	var out transitions
	for i, row := range a {
		out[i][12] = row[12]
		for j, u := range row[:12] {
			for k, v := range b[j] {
				out[i][k] = out[i][k].add(u.mul(v))
			}
		}
	}
	return out
}

func (f frozen) swaps(row []int, p dual, scale float64) dual {
	var tr [5]transitions
	for i := range 5 {
		for j := range 12 {
			var z [24]dual
			probabilities(f.logits([6]int{row[2*i], row[2*i+1], 18, j}, true), scale, z[:])
			copy(tr[i][j][:], z[:12])
			tr[i][j][12] = z[row[12]]
		}
	}
	for n := 5; n > 1; n = (n + 1) / 2 {
		for i := 0; i < n; i += 2 {
			if i+1 == n {
				tr[i/2] = tr[i]
				break
			}
			ab, ba := product(&tr[i], &tr[i+1]), product(&tr[i+1], &tr[i])
			for j := range 12 {
				for k := range 13 {
					tr[i/2][j][k] = blend(p, ba[j][k], ab[j][k])
				}
			}
		}
	}
	return tr[0][row[11]][12]
}

func fit(a []string) error {
	fs := flag.NewFlagSet(a[0], flag.ContinueOnError)
	seed := fs.Int("seed", 42, "dataset seed")
	if e := fs.Parse(a[1:]); e != nil {
		return e
	}
	if fs.NArg() != 1 || *seed < 0 || *seed > 1<<31 {
		return fmt.Errorf("expected --seed N RUN containing model.safetensors")
	}
	run := fs.Arg(0)
	if run == "." || run == ".." || filepath.Base(run) != run {
		return fmt.Errorf("invalid run")
	}
	dir := "build/train/" + run
	m := newModel(shape{8, 24, 24, 4, 5, "wm", 0}, *seed)
	if e := m.load(dir + "/model.safetensors"); e != nil {
		return e
	}
	f := frozen{m, map[[6]int][]float32{}}
	multi := a[0] == "fit-swaps"
	steps, batch, eps := 64, 16, 1e-16
	var rows [][]int
	if multi {
		steps, batch, eps = 128, 64, 1e-20
		raw, e := os.ReadFile(fmt.Sprintf("build/prepare/multi/direct-%d.json", *seed))
		if e != nil {
			return e
		}
		if e = json.Unmarshal(raw, &rows); e != nil {
			return e
		}
		if len(rows) < steps*batch {
			return fmt.Errorf("missing direct rows")
		}
		for _, row := range rows[:steps*batch] {
			if len(row) != 13 || row[11] < 0 || row[11] >= 12 || row[12] < 12 || row[12] >= 18 {
				return fmt.Errorf("invalid direct row")
			}
			for _, x := range row[:10] {
				if x < 0 || x >= 18 {
					return fmt.Errorf("invalid swap")
				}
			}
		}
	}
	rng := replay.NewRandom(*seed + 6000)
	pool := facts()
	var opt controls
	for i := 1; i <= steps; i++ {
		p, s := opt.values()
		var total dual
		for j := range batch {
			var v dual
			if multi {
				v = f.swaps(rows[(i-1)*batch+j], p, s)
			} else {
				scene, q, t, y := episode(rng, pool)
				v = f.kin(scene, q, t, y, p, s)
			}
			v.x += eps
			total = total.add(dual{-math.Log(v.x), -v.order / v.x, -v.scale / v.x})
		}
		opt.update(total, i, batch)
		if !finite(total.x) || !finite(opt.c[0]) || !finite(opt.c[1]) {
			return fmt.Errorf("nonfinite controls")
		}
		if i == 1 || i%32 == 0 {
			p, s = opt.values()
			fmt.Printf("step=%d loss=%.8g order=%.8f scale=%.8f\n", i, total.x/float64(batch), p.x, s)
		}
	}
	m.emb.x[184], m.emb.x[185] = float32(opt.c[0]), float32(opt.c[1])
	return m.export(dir + "/" + a[0] + ".safetensors")
}
