//go:build sarafm

package main

import (
	"fmt"
	"math"
)

func (w *weights) norm(key string, x []float32) []float32 {
	var a []float32
	w.chunks(key, 1, w.D, func(_ tile, b []float32) { a = b })
	y := make([]float32, len(x))
	for off := 0; off < len(x); off += w.D {
		var sum float64
		for _, v := range x[off : off+w.D] {
			sum += float64(v) * float64(v)
		}
		inv := float32(1 / math.Sqrt(sum/float64(w.D)+w.Eps))
		for i, s := range a {
			y[off+i] = x[off+i] * inv * s
		}
	}
	return y
}

// HF Llama stores paired coordinates in separate halves of each head.
func (a architecture) rotate(x []float32, heads, steps int) {
	half := a.Head / 2
	for p := 1; p < steps; p++ {
		for j := range half {
			sin, cos := math.Sincos(float64(p) * math.Pow(a.Theta, -float64(j)/float64(half)))
			c, s := float32(cos), float32(sin)
			for h := range heads {
				i := (p*heads+h)*a.Head + j
				u, v := x[i], x[i+half]
				x[i] = u*c - v*s
				x[i+half] = u*s + v*c
			}
		}
	}
}

func (a architecture) attend(begin []int, q, k, v []float32) []float32 {
	y := make([]float32, len(q))
	kv := a.KV * a.Head
	inv := 1 / math.Sqrt(float64(a.Head))
	for e, start := range begin[:len(begin)-1] {
		end := begin[e+1]
		n := end - start
		a.rotate(q[start*a.D:end*a.D], a.H, n)
		a.rotate(k[start*kv:end*kv], a.KV, n)
		score := make([]float64, n)
		for pos := start; pos < end; pos++ {
			for h := range a.H {
				p := pos*a.D + h*a.Head
				key := h / (a.H / a.KV) * a.Head
				query := q[p : p+a.Head]
				peak := math.Inf(-1)
				for j := start; j <= pos; j++ {
					z := k[j*kv+key : j*kv+key+a.Head]
					d := 0.0
					for l, u := range query {
						d += float64(u) * float64(z[l])
					}
					score[j-start] = d * inv
					peak = max(peak, d*inv)
				}
				sum := 0.0
				for j := 0; j <= pos-start; j++ {
					score[j] = math.Exp(score[j] - peak)
					sum += score[j]
				}
				result := y[p : p+a.Head]
				for j := start; j <= pos; j++ {
					z := v[j*kv+key : j*kv+key+a.Head]
					beta := float32(score[j-start] / sum)
					for l, u := range z {
						result[l] += beta * u
					}
				}
			}
		}
	}
	return y
}
func residual(x, y []float32) {
	for i := range x {
		x[i] += y[i]
	}
}

func (w *weights) block(layer int, x []float32, begin []int) {
	base := fmt.Sprintf("model.layers.%d.", layer)
	input := w.norm(base+"input_layernorm", x)
	kv := w.KV * w.Head
	q := w.linear(base+"self_attn.q_proj", input, w.D, w.D)
	k := w.linear(base+"self_attn.k_proj", input, w.D, kv)
	v := w.linear(base+"self_attn.v_proj", input, w.D, kv)
	attention := w.attend
	if w.attention != nil {
		attention = w.attention
	}
	y := attention(begin, q, k, v)
	residual(x, w.linear(base+"self_attn.o_proj", y, w.D, w.D))
	z := w.norm(base+"post_attention_layernorm", x)
	gate := w.linear(base+"mlp.gate_proj", z, w.D, w.F)
	up := w.linear(base+"mlp.up_proj", z, w.D, w.F)
	for i, f := range gate {
		gate[i] = (f / float32(1+math.Exp(-float64(f)))) * up[i]
	}
	residual(x, w.linear(base+"mlp.down_proj", gate, w.F, w.D))
}

func (w *weights) predict(d dataset) []float32 {
	x := w.embeddings(d.Tokens)
	for l := range w.Layers {
		w.block(l, x, d.Begin)
	}
	selected := make([]float32, len(d.Positions)*w.D)
	for i, p := range d.Positions {
		copy(selected[i*w.D:(i+1)*w.D], x[p*w.D:])
	}
	return w.linear("lm_head", w.norm("model.norm", selected), w.D, w.V)
}
