package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
)

// Five-layer WhiteMatter inference for the six-token local relation task.
// Prefix KV is shared by the twelve candidate query states.
type kvCache [2][2][6][4]float32
type kinMatrix [12][12]float32
type kinLayer struct{ att, ff, q, out, gate, up, down []float32 }
type kinMixer struct {
	pre, post, bias, router []float32
	proj                    [2][]float32
}
type kinNet struct {
	emb, final, boundary []float32
	layers               [5]kinLayer
	mix                  [2]kinMixer
	kn                   [2][]float32
}

func loadKin(path string, ff int) (*kinNet, error) {
	w, e := readWeights(path)
	if e != nil {
		return nil, e
	}
	get := func(k string, n int) []float32 {
		v := w[k]
		delete(w, k)
		if len(v) != n && e == nil {
			e = fmt.Errorf("%s: bad tensor %s", path, k)
		}
		return v
	}
	m := &kinNet{emb: get("embed.weight", 192), final: get("final.weight", 8), boundary: get("boundary", 16)}
	for i := range m.layers {
		k := fmt.Sprintf("layers.%d.", i)
		m.layers[i] = kinLayer{get(k+"att.weight", 8), get(k+"ff.weight", 8), get(k+"q.weight", 64), get(k+"out.weight", 64), get(k+"gate.weight", 8*ff), get(k+"up.weight", 8*ff), get(k+"down.weight", 8*ff)}
	}
	for i, k := range []string{"kmix.", "vmix."} {
		m.mix[i] = kinMixer{get(k+"pre.weight", 8), get(k+"post.weight", 8), get(k+"router.bias", 10), get(k+"router.weight", 240), [2][]float32{get(k+"proj.0.weight", 32), get(k+"proj.1.weight", 32)}}
		m.kn[i] = get(fmt.Sprintf("kn.%d.weight", i), 4)
	}
	if e != nil {
		return nil, e
	}
	if len(w) != 0 {
		return nil, fmt.Errorf("unused tensors in %s", path)
	}
	return m, nil
}
func rms(x, w []float32) {
	a := float32(1 / math.Sqrt(float64(dot(x, x)/float32(len(x))+1e-5)))
	for i := range x {
		x[i] = x[i] * a * w[i]
	}
}
func rotateKin(x []float32, t int) {
	for j, f := range []float64{1, .01} {
		s, c := math.Sincos(float64(t) * f)
		i := j * 2
		x[i], x[i+1] = x[i]*float32(c)-x[i+1]*float32(s), x[i]*float32(s)+x[i+1]*float32(c)
	}
}
func (m *kinNet) forward(id, pos int, cache *kvCache) [8]float32 {
	var states [5][8]float32
	var x [8]float32
	copy(x[:], m.emb[id*8:])
	for l, b := range m.layers {
		states[l] = x
		y := x
		rms(y[:], b.att)
		var q, ctx [8]float32
		project(q[:], b.q, y[:])
		for _, h := range []int{0, 4} {
			rotateKin(q[h:h+4], pos)
			var att [6]float32
			for j := 0; j <= pos; j++ {
				att[j] = .5 * dot(q[h:h+4], cache[0][l%2][j][:])
			}
			softmax(att[:pos+1])
			for j, v := range att[:pos+1] {
				for i := range 4 {
					ctx[h+i] += v * cache[1][l%2][j][i]
				}
			}
		}
		for i := range x {
			x[i] += dot(ctx[:], b.out[i*8:])
		}
		y = x
		rms(y[:], b.ff)
		var buf [88]float32
		z := buf[:len(b.gate)/8]
		project(z, b.gate, y[:])
		for i, v := range z {
			z[i] = v / (1 + float32(math.Exp(-float64(v)))) * dot(y[:], b.up[8*i:])
		}
		for i := range x {
			x[i] += dot(z, b.down[i*len(z):])
		}
	}
	if pos == 5 {
		rms(x[:], m.final)
		return x
	}
	for r, b := range m.mix {
		z := states
		for j := range z {
			rms(z[j][:], b.pre)
		}
		for c := range 2 {
			var mixed [8]float32
			for j, h := range z {
				idx := c*5 + j
				a := b.bias[idx]
				for i := range 3 {
					a += dot(z[2*i][:], b.router[idx*24+i*8:])
				}
				for i, v := range h {
					mixed[i] += a * v
				}
			}
			rms(mixed[:], b.post)
			dst := cache[r][c][pos+1][:]
			project(dst, b.proj[c], mixed[:])
			if r == 0 {
				rms(dst, m.kn[c])
				rotateKin(dst, pos)
			}
		}
	}
	return x
}
func (m *kinNet) prefix(key [4]int) kvCache {
	var cache kvCache
	for j := range 4 {
		copy(cache[j/2][j%2][0][:], m.boundary[j*4:])
	}
	for pos, id := range key {
		m.forward(id, pos, &cache)
	}
	m.forward(18, 4, &cache)
	return cache
}
func (m *kinNet) matrix(cache *kvCache, scale float32) kinMatrix {
	var y kinMatrix
	for q := range y {
		x := m.forward(q, 5, cache)
		project(y[q][:], m.emb, x[:])
		for i := range y[q] {
			y[q][i] *= scale
		}
		softmax(y[q][:])
	}
	return y
}

type connection struct {
	Weights [3][3]float32
	Bridge  [3][2][2][4][4]float32
}

func (d *connection) exchange(kv [3]kvCache) [3]kvCache {
	h := kv
	for range 2 {
		next := kv
		for i := range 3 {
			for r := range 2 {
				for c := range 2 {
					for t := range 6 {
						var sum [4]float32
						for donor := range 2 {
							w := d.Bridge[i][donor][r]
							for j, x := range h[(i+donor+1)%3][r][c][t] {
								for k := range 4 {
									sum[k] += x * w[j][k]
								}
							}
						}
						for j, a := range sum {
							next[i][r][c][t][j] += .15 * a
						}
					}
				}
			}
		}
		h = next
	}
	return h
}

type kinRun struct {
	single       *kinNet
	experts      [3]*kinNet
	c, d         connection
	order, scale float32
	tables       map[[4]int]map[string]*kinMatrix
}

func loadRun(exp, seed string) (*kinRun, error) {
	r := &kinRun{tables: make(map[[4]int]map[string]*kinMatrix)}
	var e error
	if exp == "kin" {
		r.single, e = loadKin("ja/kin/wm_"+seed+".safetensors", 24)
		if e != nil {
			return nil, e
		}
		r.order = 1 / (1 + float32(math.Exp(-4*float64(r.single.emb[184]))))
		r.scale = float32(math.Exp(float64(r.single.emb[185])))
		return r, nil
	}
	path := func(tag string) string { return "ja/mix4/" + tag + "_" + seed }
	r.order = .9995
	r.scale = 1
	r.single, e = loadKin(path("A")+".safetensors", 88)
	if e != nil {
		return nil, e
	}
	for i, k := range []string{"O", "L", "P"} {
		r.experts[i], e = loadKin(path(k)+".safetensors", 24)
		if e != nil {
			return nil, e
		}
	}
	for k, conn := range map[string]*connection{"C": &r.c, "D": &r.d} {
		data, e := os.ReadFile(path(k) + ".json")
		if e != nil {
			return nil, e
		}
		if e = json.Unmarshal(data, conn); e != nil {
			return nil, e
		}
	}
	return r, nil
}
func (r *kinRun) local(key [4]int, mode string) *kinMatrix {
	if v := r.tables[key]; v != nil {
		return v[mode]
	}
	kv := r.single.prefix(key)
	a := r.single.matrix(&kv, r.scale)
	values := map[string]*kinMatrix{"A": &a, "correct": &a}
	r.tables[key] = values
	if r.experts[0] != nil {
		var base [3]kvCache
		for i, m := range r.experts {
			base[i] = m.prefix(key)
		}
		shared := r.d.exchange(base)
		for _, k := range []string{"B", "C", "D", "D_noKV", "D_uniform"} {
			values[k] = new(kinMatrix)
		}
		for i, m := range r.experts {
			v, w := m.matrix(&base[i], 1), m.matrix(&shared[i], 1)
			values[[]string{"O", "L", "P"}[i]] = &v
			c, d := r.c.Weights[key[2]-12][i], r.d.Weights[key[2]-12][i]
			for j := range v {
				for k, x := range v[j] {
					values["B"][j][k] += x / 3
					values["C"][j][k] += x * c
					values["D"][j][k] += w[j][k] * d
					values["D_noKV"][j][k] += x * d
					values["D_uniform"][j][k] += w[j][k] / 3
				}
			}
		}
	}
	return values[mode]
}

// A fact that changes state terminates this hop. Query hops instead use
// ordinary matrix multiplication. Preserve the original balanced tree order.
func foldKin(buf []kinMatrix, order float32, facts bool) kinMatrix {
	for len(buf) > 1 {
		for j := 0; j < len(buf); j += 2 {
			if j+1 == len(buf) {
				buf[j/2] = buf[j]
				break
			}
			a, b := &buf[j], &buf[j+1]
			var out kinMatrix
			for i := range out {
				for k := range out[i] {
					var ab, ba float32
					if facts {
						ab = a[i][i] * b[i][k]
						ba = b[i][i] * a[i][k]
						if i != k {
							ab += a[i][k]
							ba += b[i][k]
						}
					} else {
						for h := range 12 {
							ab += a[i][h] * b[h][k]
							ba += b[i][h] * a[h][k]
						}
					}
					out[i][k] = order*ba + (1-order)*ab
				}
			}
			buf[j/2] = out
		}
		buf = buf[:(len(buf)+1)/2]
	}
	return buf[0]
}
func (r *kinRun) distribution(mode string, facts [][]int, q []int) [12]float32 {
	if mode == "final_mean" {
		var avg [12]float32
		for _, name := range []string{"O", "L", "P"} {
			for j, v := range r.distribution(name, facts, q) {
				avg[j] += v / 3
			}
		}
		return avg
	}
	factOrder, pathOrder := r.order, r.order
	wrongTags := mode == "wrong_tags"
	switch mode {
	case "symmetric":
		factOrder, pathOrder = .5, .5
		mode = "correct"
	case "reverse_query":
		pathOrder = 1 - pathOrder
		mode = "correct"
	case "wrong_tags":
		mode = "correct"
	}
	var paths [7]kinMatrix
	var ready [3]bool
	var table [3]kinMatrix
	for j, t := range q[:len(q)-1] {
		idx := t - 12
		if !ready[idx] {
			var buf [29]kinMatrix
			for i, f := range facts {
				tag := f[2]
				if wrongTags {
					tag = 12 + (tag-12+1)%3
				}
				buf[i] = *r.local([4]int{f[0], f[1], tag, t}, mode)
			}
			table[idx] = foldKin(buf[:len(facts)], factOrder, true)
			ready[idx] = true
		}
		paths[j] = table[idx]
	}
	return foldKin(paths[:len(q)-1], pathOrder, false)[q[len(q)-1]]
}
func (r *kinRun) answer(mode string, facts [][]int, q []int) int {
	v := r.distribution(mode, facts, q)
	best := 0
	for i, x := range v {
		if x > v[best] {
			best = i
		}
	}
	return best
}
func newPredictor() func(string, string, string, [][]int, []int) (int, error) {
	var last string
	var r *kinRun
	return func(exp, seed, mode string, facts [][]int, q []int) (int, error) {
		if last != exp+seed {
			var e error
			r, e = loadRun(exp, seed)
			if e != nil {
				return 0, e
			}
			last = exp + seed
		}
		if len(facts) != 29 || len(q) < 2 || len(q) > 8 {
			return 0, fmt.Errorf("invalid scene size")
		}
		return r.answer(mode, facts, q), nil
	}
}

// scoreKin uses the same strict causal evaluator as the historical report.
func scoreKin(path string) error {
	m, e := loadKin(path, 24)
	if e != nil {
		return e
	}
	r := &kinRun{single: m, tables: make(map[[4]int]map[string]*kinMatrix), order: 1 / (1 + float32(math.Exp(-4*float64(m.emb[184])))), scale: float32(math.Exp(float64(m.emb[185])))}
	rows, e := cases()
	if e != nil {
		return e
	}
	correct := 0
	for _, x := range rows {
		if words[r.answer("correct", x.Facts, x.Question)] == x.Answer {
			correct++
		}
	}
	fmt.Printf("kin held_out %d/%d (%.2f%%)\n", correct, len(rows), 100*float64(correct)/float64(len(rows)))
	return nil
}
