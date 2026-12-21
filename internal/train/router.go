package train

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"path/filepath"
	"slices"

	"github.com/ieee0824/pi-llm/internal/replay"
)

type adam struct {
	a    vec
	u, v []float32
}

func parameter(n int) adam { return adam{alloc(n), make([]float32, n), make([]float32, n)} }
func (o adam) step(n, step int, rate float64, correct bool) {
	b1, b2 := 1., 1.
	if correct {
		b1 -= math.Pow(.9, float64(step))
		b2 -= math.Pow(.999, float64(step))
	}
	for j, g := range o.a.g {
		g /= float32(n)
		o.u[j] = .9*o.u[j] + .1*g
		o.v[j] = .999*o.v[j] + .001*g*g
		o.a.x[j] -= float32(rate * (float64(o.u[j]) / b1) / (math.Sqrt(float64(o.v[j])/b2) + 1e-8))
	}
	clear(o.a.g)
}

func saveJSON(path string, v any) error {
	return atomic(path, func(w *bufio.Writer) error { return json.NewEncoder(w).Encode(v) })
}

func router(a []string) error {
	fs := flag.NewFlagSet(a[0], flag.ContinueOnError)
	seed := fs.Int("seed", 42, "sampling seed")
	person := fs.String("person", "person3", "person, person3 or person_aux")
	timeTag := fs.String("time", "time_shift", "time, time3 or time_shift")
	if e := fs.Parse(a[1:]); e != nil {
		return e
	}
	if *seed < 0 || *seed > 1<<31 {
		return fmt.Errorf("invalid seed")
	}
	if a[0] == "fit-mix" {
		if fs.NArg() != 4 {
			return fmt.Errorf("fit-mix [--seed N] RUN O.safetensors L.safetensors P.safetensors")
		}
	} else if fs.NArg() != 5 || !slices.Contains([]string{"person", "person3", "person_aux"}, *person) || !slices.Contains([]string{"time", "time3", "time_shift"}, *timeTag) {
		return fmt.Errorf("fit-gate [--person TAG --time TAG] RUN GRAMMAR PERSON TIME LEX")
	}
	run := fs.Arg(0)
	if run == "." || run == ".." || filepath.Base(run) != run {
		return fmt.Errorf("invalid run name")
	}
	dir := "build/train/" + run
	if a[0] == "fit-mix" {
		return fitMix(dir, fs.Args()[1:], *seed)
	}
	return fitGate(dir, fs.Args()[1:], []string{"grammar", *person, *timeTag, "lex"})
}

func fitGate(dir string, paths, tags []string) error {
	c := config{Task: "joint", Arch: "tf", Width: 8}
	s, _, _ := c.spec()
	d, e := c.dataset(s, "phrase/gate.jsonl")
	if e != nil {
		return e
	}
	type target struct {
		prev int
		prob [4]float32
	}
	var gold []target
	for j, path := range paths {
		c.Task = tags[j]
		s, _, e = c.spec()
		if e != nil {
			return e
		}
		m := newModel(s, 0)
		if e = m.load(path); e != nil {
			return e
		}
		idx := 0
		t := tape{eval: true}
		for _, a := range d.rows {
			h := m.forward(&t, a.ids[:len(a.ids)-1], 0)
			for _, k := range a.targets {
				z := t.linear(m.emb, t.norm(m.final, h[k-1]))
				softmax(z.x)
				if j == 0 {
					gold = append(gold, target{prev: a.ids[k-1]})
				}
				gold[idx].prob[j] = z.x[a.ids[k]]
				idx++
			}
		}
	}
	opt := parameter(52 * 4)
	for i := 1; i <= 300; i++ {
		weights := slices.Clone(opt.a.x)
		for w := range slices.Chunk(weights, 4) {
			softmax(w)
		}
		var loss float64
		for _, v := range gold {
			off := v.prev * 4
			w := weights[off : off+4]
			p := dot(w, v.prob[:]) + 1e-20
			loss -= math.Log(float64(p))
			for j, x := range w {
				opt.a.g[off+j] += x * (1 - v.prob[j]/p)
			}
		}
		opt.step(len(gold), i, .04, false)
		if i == 300 {
			fmt.Printf("gate targets=%d loss=%.7f\n", len(gold), loss/float64(len(gold)))
		}
	}
	names := make([]string, 52)
	names[0], names[1] = "<pad>", "<end>"
	for r, i := range alphabet() {
		names[i] = string(r)
	}
	out := map[string][]float32{}
	for i, k := range names {
		w := opt.a.x[i*4 : i*4+4]
		softmax(w)
		out[k] = w
	}
	return saveJSON(dir+"/gate.json", out)
}

// The frozen prefix has six slots: the boundary and five pooled tokens.
type prefix [2][2][6]vec

func (m *model) prefix(ids []int) prefix {
	var p prefix
	t := tape{eval: true}
	for r := range 2 {
		for c := range 2 {
			p[r][c][0] = m.w["boundary"].part((2*r+c)*4, 4)
		}
	}
	for i, id := range ids[:5] {
		h := m.emb.part(id*8, 8)
		var states [5]vec
		for j, b := range m.blocks {
			states[j] = h
			q := t.rotate(t.linear(b.q, t.norm(b.att, h)), 4, i)
			h = m.layer(&t, b, h, q, p.past(j % 2)[:i+1])
		}
		for c, pair := range m.pool(&t, states, i, 0) {
			p[0][c][i+1], p[1][c][i+1] = pair.k, pair.v
		}
	}
	return p
}

func (p *prefix) past(c int) []kv {
	v := make([]kv, 6)
	for i := range 6 {
		v[i] = kv{p[0][c][i], p[1][c][i]}
	}
	return v
}

func (m *model) finish(t *tape, p *prefix, q int) vec {
	h := m.emb.part(q*8, 8)
	for j, b := range m.blocks {
		z := t.rotate(t.linear(b.q, t.norm(b.att, h)), 4, 5)
		h = m.layer(t, b, h, z, p.past(j%2))
	}
	return t.linear(m.emb.part(0, 96), t.norm(m.final, h))
}

type prefixes [3]prefix

// Donor vectors multiply a shared 4x4 matrix on the right, separately for K and V.
func exchange(t *tape, base *prefixes, bridge vec) *prefixes {
	in := base
	for range 2 {
		prev := in
		out := new(prefixes)
		for i := range 3 {
			for r := range 2 {
				for c := range 2 {
					for j := range 6 {
						z := alloc(4)
						copy(z.x, base[i][r][c][j].x)
						for l := range 2 {
							src := prev[(i+l+1)%3][r][c][j]
							w := bridge.part(((i*2+l)*2+r)*16, 16)
							for k, x := range src.x {
								axpy(z.x, w.x[k*4:k*4+4], .15*x)
							}
						}
						out[i][r][c][j] = z
					}
				}
			}
		}
		t.push(func() {
			for i := range 3 {
				for r := range 2 {
					for c := range 2 {
						for j := range 6 {
							dy := out[i][r][c][j].g
							for l := range 2 {
								src := prev[(i+l+1)%3][r][c][j]
								w := bridge.part(((i*2+l)*2+r)*16, 16)
								for k, x := range src.x {
									axpy(w.g[k*4:], dy, .15*x)
									if prev != base {
										src.g[k] += .15 * dot(dy, w.x[k*4:])
									}
								}
							}
						}
					}
				}
			}
		})
		in = out
	}
	return in
}

func fitMix(dir string, paths []string, seed int) error {
	c := config{Task: "mix-O", Width: 8, Arch: "wm", Seed: seed}
	s, path, _ := c.spec()
	d, e := c.dataset(s, path)
	if e != nil {
		return e
	}
	var ms [3]*model
	for i, path := range paths {
		ms[i] = newModel(s, 0)
		if e = ms[i].load(path); e != nil {
			return e
		}
	}
	cache := map[[4]int]*prefixes{}
	for _, a := range d.rows {
		key := [4]int(a.ids)
		if cache[key] != nil {
			continue
		}
		p := new(prefixes)
		for j, m := range ms {
			p[j] = m.prefix(a.ids)
		}
		cache[key] = p
	}
	for _, mode := range []string{"C", "D"} {
		rng := replay.NewRandom(seed + 902)
		gate, bridge := parameter(9), parameter(192)
		var curve [][]float64
		for step := 1; step <= 240; step++ {
			weights := slices.Clone(gate.a.x)
			for w := range slices.Chunk(weights, 3) {
				softmax(w)
			}
			var loss float64
			for tag, groups := range d.pools {
				for _, g := range groups {
					for range 8 {
						row := d.rows[g[rng.Below(len(g))]].ids
						t := tape{eval: mode == "C"}
						p := cache[[4]int(row)]
						if !t.eval {
							p = exchange(&t, p, bridge.a)
						}
						var z [3]vec
						var probs [3]float32
						for i, m := range ms {
							z[i] = m.finish(&t, &p[i], row[5])
							softmax(z[i].x)
							probs[i] = z[i].x[row[6]]
						}
						w := weights[tag*3 : tag*3+3]
						pr := dot(w, probs[:]) + 1e-12
						loss -= math.Log(float64(pr))
						for i, h := range z {
							gate.a.g[tag*3+i] += w[i] * (1 - probs[i]/pr)
							scale := w[i] * probs[i] / pr
							axpy(h.g, h.x, scale)
							h.g[row[6]] -= scale
						}
						t.back()
					}
				}
			}
			gate.step(96, step, .08, true)
			bridge.step(96, step, .008, true)
			for _, m := range ms {
				m.clear()
			}
			if step == 1 || step%60 == 0 {
				curve = append(curve, []float64{float64(step), loss / 96})
				fmt.Printf("%s step=%d loss=%.7f\n", mode, step, loss/96)
			}
		}
		scores := slices.Collect(slices.Chunk(gate.a.x, 3))
		weights := slices.Collect(slices.Chunk(slices.Clone(gate.a.x), 3))
		for _, w := range weights {
			softmax(w)
		}
		info := map[string]any{"scores": scores, "weights": weights, "curve": curve}
		if mode == "D" {
			var w [3][2][2][4][4]float32
			for i, x := range bridge.a.x {
				w[i/64][i/32%2][i/16%2][i/4%4][i%4] = x
			}
			info["bridge"] = w
		}
		if e = saveJSON(dir+"/"+mode+".json", info); e != nil {
			return e
		}
	}
	return nil
}
