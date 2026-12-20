// Package train implements CPU training without a native tensor runtime.
package train

import (
	"math"
	"slices"
)

// Views share both storage and adjoints. The tape lives for one sequence,
// while parameter gradients accumulate across the minibatch.
type vec struct{ x, g []float32 }
type tape struct {
	ops  []func()
	eval bool
}

func (t *tape) push(f func()) {
	if !t.eval {
		t.ops = append(t.ops, f)
	}
}

func (t *tape) back() {
	for i := len(t.ops) - 1; i >= 0; i-- {
		t.ops[i]()
	}
}

func alloc(n int) vec           { a := make([]float32, 2*n); return vec{a[:n:n], a[n:]} }
func (a vec) part(i, n int) vec { return vec{a.x[i : i+n], a.g[i : i+n]} }
func dot(a, b []float32) float32 {
	var v float32
	for i, x := range a {
		v += x * b[i]
	}
	return v
}

func axpy(y, x []float32, k float32) {
	for i, v := range x {
		y[i] += v * k
	}
}

func (t *tape) add(a, b vec) vec {
	c := alloc(len(a.x))
	for i, x := range a.x {
		c.x[i] = x + b.x[i]
	}
	t.push(func() { axpy(a.g, c.g, 1); axpy(b.g, c.g, 1) })
	return c
}

func (t *tape) linear(w, a vec) vec {
	d := len(a.x)
	b := alloc(len(w.x) / d)
	for i := range b.x {
		b.x[i] = dot(a.x, w.x[i*d:])
	}
	t.push(func() {
		for i, g := range b.g {
			if g != 0 {
				axpy(w.g[i*d:], a.x, g)
				axpy(a.g, w.x[i*d:i*d+d], g)
			}
		}
	})
	return b
}

func (t *tape) norm(w, a vec) vec {
	d := len(w.x)
	b := alloc(len(a.x))
	sc := make([]float32, len(a.x)/d)
	for j := range sc {
		p := j * d
		x := a.x[p : p+d]
		s := float32(1 / math.Sqrt(float64(dot(x, x))/float64(d)+1e-5))
		sc[j] = s
		for i, v := range x {
			b.x[p+i] = v * s * w.x[i]
		}
	}
	t.push(func() {
		for j, s := range sc {
			p := j * d
			correction := dot(b.x[p:p+d], b.g[p:]) * s * s / float32(d)
			for i, v := range a.x[p : p+d] {
				g := b.g[p+i]
				w.g[i] += g * v * s
				a.g[p+i] += g*w.x[i]*s - v*correction
			}
		}
	})
	return b
}

func (t *tape) rotate(a vec, h, pos int) vec {
	if pos == 0 {
		return a
	}
	b := alloc(len(a.x))
	cs := make([]float32, h)
	for i := 0; i < h; i += 2 {
		s, c := math.Sincos(float64(pos) * math.Pow(10000, -float64(i)/float64(h)))
		cs[i], cs[i+1] = float32(c), float32(s)
	}
	for i := 0; i < len(a.x); i += 2 {
		c, s := cs[i%h], cs[i%h+1]
		b.x[i] = a.x[i]*c - a.x[i+1]*s
		b.x[i+1] = a.x[i]*s + a.x[i+1]*c
	}
	t.push(func() {
		for i := 0; i < len(a.x); i += 2 {
			c, s := cs[i%h], cs[i%h+1]
			a.g[i] += b.g[i]*c + b.g[i+1]*s
			a.g[i+1] += b.g[i+1]*c - b.g[i]*s
		}
	})
	return b
}

func (t *tape) swiglu(g, u vec) vec {
	b := alloc(len(g.x))
	sig := make([]float32, len(g.x))
	for i, x := range g.x {
		sig[i] = 1 / (1 + float32(math.Exp(-float64(x))))
		b.x[i] = x * sig[i] * u.x[i]
	}
	t.push(func() {
		for i, s := range sig {
			g.g[i] += b.g[i] * u.x[i] * s * (1 + g.x[i]*(1-s))
			u.g[i] += b.g[i] * g.x[i] * s
		}
	})
	return b
}

func (t *tape) gelu(a vec) vec {
	b := alloc(len(a.x))
	slope := make([]float32, len(a.x))
	for i, x := range a.x {
		p := float32(.5 * (1 + math.Erf(float64(x)/math.Sqrt2)))
		b.x[i] = p * x
		slope[i] = p + x*float32(math.Exp(-.5*float64(x*x))/math.Sqrt(2*math.Pi))
	}
	t.push(func() {
		for i, v := range slope {
			a.g[i] += v * b.g[i]
		}
	})
	return b
}

func softmax(a []float32) float64 {
	peak := slices.Max(a)
	var sum float64
	for i, x := range a {
		p := math.Exp(float64(x - peak))
		sum += p
		a[i] = float32(p)
	}
	for i := range a {
		a[i] /= float32(sum)
	}
	return float64(peak) + math.Log(sum)
}

type kv struct{ k, v vec }

func (t *tape) attention(q vec, cache []kv, h int, shift int) vec {
	n := len(cache)
	d := len(q.x)
	scale := float32(1 / math.Sqrt(float64(h)))
	out := alloc(d)
	weights := make([]float32, d/h*n)
	group := d / len(cache[0].v.x)
	for j := range d / h {
		p := weights[j*n : (j+1)*n]
		offset := j / group * h
		skip := 0
		if j == 0 {
			skip = shift
		}
		for i := skip; i < n; i++ {
			p[i] = scale * dot(q.x[j*h:j*h+h], cache[i-skip].k.x[offset:])
		}
		softmax(p)
		for i, w := range p {
			axpy(out.x[j*h:], cache[i].v.x[offset:offset+h], w)
		}
	}
	t.push(func() {
		for j := range d / h {
			p := weights[j*n : (j+1)*n]
			offset := j / group * h
			skip := 0
			if j == 0 {
				skip = shift
			}
			dy := out.g[j*h : j*h+h]
			mean := dot(dy, out.x[j*h:])
			for i, w := range p {
				axpy(cache[i].v.g[offset:], dy, w)
				if i < skip {
					continue
				}
				ds := w * (dot(dy, cache[i].v.x[offset:]) - mean) * scale
				k := cache[i-skip].k.part(offset, h)
				axpy(q.g[j*h:], k.x, ds)
				axpy(k.g, q.x[j*h:j*h+h], ds)
			}
		}
	})
	return out
}

// Seed reverse mode directly with the derivative of log-sum-exp.
func crossEntropy(z vec, y int) (float64, bool) {
	best := slices.Index(z.x, slices.Max(z.x))
	target := z.x[y]
	copy(z.g, z.x)
	loss := softmax(z.g) - float64(target)
	z.g[y]--
	return loss, best == y
}
