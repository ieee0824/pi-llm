package main

import (
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"math"
)

// Deliberately independent reference. Dense SGEMM over fully expanded
// weights, standard exp and trigonometry, BF16 KV like the device.
const (
	d    = q.D
	kv   = q.KV
	head = q.H
)

type reference struct {
	profile q.Profile
	m       q.Model
	imp     q.Importance
	observe func(string, []float32, int)
	cache   [][2][]float32
	pos     int
}

func (r *reference) linear(key string, x []float32, k int) []float32 {
	w := r.m[key]
	m, n := len(w)/k, len(x)/k
	if r.observe != nil {
		r.observe(key, x, k)
	}
	if r.imp != nil {
		a := r.imp[key]
		if a == nil {
			a = make([]float64, k)
			r.imp[key] = a
		}
		for j, v := range x {
			a[j%k] += float64(v) * float64(v)
		}
	}
	y := make([]float32, m*n)
	product(x, w, y, n, m, k)
	return y
}

func norm(x, w []float32) []float32 {
	d := len(w)
	y := make([]float32, len(x))
	for i := 0; i < len(x); i += d {
		s := 0.0
		for _, v := range x[i : i+d] {
			s += float64(v) * float64(v)
		}
		inv := float32(1 / math.Sqrt(s/float64(d)+1e-6))
		for a, v := range x[i : i+d] {
			y[i+a] = v * inv * w[a]
		}
	}
	return y
}
func rotate(x []float32, t, head int) {
	for i := 0; i < head/2; i++ {
		angle := float64(t) * math.Pow(1e6, -float64(2*i)/float64(head))
		sv, cv := math.Sincos(angle)
		s, c := float32(sv), float32(cv)
		for j := i; j < len(x); j += head {
			a, b := x[j], x[j+head/2]
			x[j], x[j+head/2] = a*c-b*s, a*s+b*c
		}
	}
}

func (r *reference) forward(ids []int, tail int) []float32 {
	return r.forwardRows(ids, tail, nil)
}

// Non-nil streams batch one new token from each independent sequence.
// Only the dense weight reads are shared. RoPE and KV are per sequence.
func (r *reference) forwardRows(ids []int, tail int, streams []*reference) []float32 {
	dim := r.profile.Dimensions()
	d, kv, head := dim.D, dim.KV, dim.H
	n := len(ids)
	if streams != nil && (len(streams) != n || tail != n) {
		panic("one token per stream")
	}
	row := func(i int) (*reference, int) {
		if streams != nil {
			return streams[i], streams[i].pos
		}
		return r, r.pos + i
	}
	x := make([]float32, d*n)
	for i, id := range ids {
		copy(x[i*d:], r.m[q.Emb][id*d:(id+1)*d])
	}
	size := r.pos + n
	if r.cache == nil {
		r.cache = make([][2][]float32, dim.L)
	}
	for _, s := range streams {
		if s.profile != r.profile {
			panic("mismatched reference streams")
		}
		if s.cache == nil {
			s.cache = make([][2][]float32, dim.L)
		}
		size = max(size, s.pos+1)
	}
	scores := make([]float64, size)
	for l := 0; l < dim.L; l++ {
		key := func(s string) string { return q.Layer(l, s) }
		a := norm(x, r.m[key("input_layernorm.weight")])
		linear := func(name string) []float32 {
			base := key("self_attn." + name + "_proj")
			y := r.linear(base+".weight", a, d)
			b := r.m[base+".bias"]
			for j := range y {
				y[j] += b[j%len(b)]
			}
			return y
		}
		queries, keys, values := linear("q"), linear("k"), linear("v")
		for i := 0; i < n; i++ {
			_, pos := row(i)
			rotate(queries[i*d:(i+1)*d], pos, head)
			rotate(keys[i*kv:(i+1)*kv], pos, head)
		}
		for _, v := range [][]float32{keys, values} {
			for i, x := range v {
				u := math.Float32bits(x)
				v[i] = math.Float32frombits((u + 0x7fff + (u >> 16 & 1)) & 0xffff0000)
			}
		}
		context := make([]float32, d*n)
		for i := 0; i < n; i++ {
			owner, pos := row(i)
			cache := &owner.cache[l]
			cache[0] = append(cache[0], keys[i*kv:(i+1)*kv]...)
			cache[1] = append(cache[1], values[i*kv:(i+1)*kv]...)
			for h := 0; h < d/head; h++ {
				start := i*d + h*head
				query := queries[start : start+head]
				off := h / (d / kv) * head
				peak := math.Inf(-1)
				for t := 0; t <= pos; t++ {
					k := cache[0][t*kv+off:]
					var z float32
					for j, x := range query {
						z += x * k[j]
					}
					scores[t] = float64(z) / math.Sqrt(float64(head))
					peak = max(peak, scores[t])
				}
				sum := 0.0
				for t := 0; t <= pos; t++ {
					scores[t] = math.Exp(scores[t] - peak)
					sum += scores[t]
				}
				for t := 0; t <= pos; t++ {
					v := cache[1][t*kv+off:]
					p := float32(scores[t] / sum)
					for j := 0; j < head; j++ {
						context[start+j] += p * v[j]
					}
				}
			}
		}
		o := r.linear(key("self_attn.o_proj.weight"), context, d)
		for i := range x {
			x[i] += o[i]
		}
		a = norm(x, r.m[key("post_attention_layernorm.weight")])
		gate := r.linear(key("mlp.gate_proj.weight"), a, d)
		up := r.linear(key("mlp.up_proj.weight"), a, d)
		for i, v := range gate {
			gate[i] = v / float32(1+math.Exp(-float64(v))) * up[i]
		}
		down := r.linear(key("mlp.down_proj.weight"), gate, dim.F)
		for i := range x {
			x[i] += down[i]
		}
	}
	if streams == nil {
		r.pos += n
	} else {
		for _, s := range streams {
			s.pos++
		}
	}
	return r.linear(q.Emb, norm(x[(n-tail)*d:], r.m[q.Final]), d)
}

func top(x []float32) (int, int) {
	a, b := 0, 1
	if x[b] > x[a] {
		a, b = b, a
	}
	for i := 2; i < len(x); i++ {
		if x[i] > x[a] {
			a, b = i, a
		} else if x[i] > x[b] {
			b = i
		}
	}
	return a, b
}
