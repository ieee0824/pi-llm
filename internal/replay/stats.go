package replay

import (
	"fmt"
	"math"
	"math/bits"
	"sort"
	"strings"
)

// MT19937 with the single-word integer seed and sampling conventions used
// by the historical generators. Keeping the stream reproduces identical worlds.
type stream struct {
	a [624]uint32
	i int
}

func seeded(seed int) *stream {
	r := &stream{i: 624}
	a := r.a[:]
	a[0] = 19650218
	for i := 1; i < 624; i++ {
		a[i] = 1812433253*(a[i-1]^(a[i-1]>>30)) + uint32(i)
	}
	i := 1
	for k := range 1247 {
		x := a[i-1] ^ (a[i-1] >> 30)
		if k < 624 {
			a[i] = (a[i] ^ (x * 1664525)) + uint32(seed)
		} else {
			a[i] = (a[i] ^ (x * 1566083941)) - uint32(i)
		}
		i++
		if i == 624 {
			a[0] = a[623]
			i = 1
		}
	}
	a[0] = 1 << 31
	return r
}
func (r *stream) next() uint32 {
	if r.i == 624 {
		for j := range r.a {
			u := r.a[j]&0x80000000 | r.a[(j+1)%624]&0x7fffffff
			r.a[j] = r.a[(j+397)%624] ^ (u >> 1)
			if u&1 != 0 {
				r.a[j] ^= 0x9908b0df
			}
		}
		r.i = 0
	}
	x := r.a[r.i]
	r.i++
	x ^= x >> 11
	x ^= x << 7 & 0x9d2c5680
	x ^= x << 15 & 0xefc60000
	return x ^ (x >> 18)
}
func (r *stream) below(n int) int {
	for {
		x := int(r.next() >> (32 - bits.Len(uint(n))))
		if x < n {
			return x
		}
	}
}
func (r *stream) uniform() float64 {
	return (float64(r.next()>>5)*67108864 + float64(r.next()>>6)) / 9007199254740992
}

func mean(x []float64) float64 {
	var v float64
	for _, y := range x {
		v += y
	}
	return v / float64(len(x))
}
func interval(x []float64, block int) (float64, float64, float64) {
	require(len(x)%block == 0 && len(x) > block, "invalid block size")
	var means []float64
	for i := 0; i < len(x); i += block {
		means = append(means, mean(x[i:i+block]))
	}
	a := mean(means)
	var s float64
	for _, m := range means {
		s += (m - a) * (m - a)
	}
	w := 1.96 * math.Sqrt(s/float64(len(means)*(len(means)-1)))
	return a, a - w, a + w
}
func (p *report) context() {
	losses := map[string][]float64{}
	runs := map[string]map[string][]any{}
	for _, r := range table("context/scores", 156) {
		tag, k := r["model"], r["test"]
		key := tag + "/" + k
		if runs[tag] == nil {
			runs[tag] = obs[map[string][]any](p, "context/"+tag)
		}
		data := runs[tag][k]
		r.eq("n", len(data))
		var hits []float64
		if r["nll"] != "" {
			for _, x := range data {
				pair := x.([]any)
				losses[key] = append(losses[key], pair[0].(float64))
				hit := pair[1] == true || pair[1] == float64(1)
				hits = append(hits, float64(bit(hit))*100)
			}
			v := mean(losses[key])
			r.verify("nll", v)
			r.verify("ppl", math.Exp(v))
			p.value("context", "NLL", k, tag, "", v, rescored)
			p.value("context", "PPL", k, tag, "", math.Exp(v), rescored)
		} else {
			for _, x := range data {
				v := x.(float64)
				hits = append(hits, float64(bit(v > 0)*100+bit(v == 0)*50))
			}
			block := 2
			if strings.HasPrefix(k, "bind") {
				block = 4
			}
			_, lo, hi := interval(hits, block)
			r.verify("acc_lo", lo)
			r.verify("acc_hi", hi)
			p.value("context", "正解率・下限", k, tag, "", lo, rescored)
			p.value("context", "正解率・上限", k, tag, "", hi, rescored)
		}
		r.verify("accuracy_pct", mean(hits))
		p.value("context", "正解率", k, tag, "", mean(hits), rescored)
	}
	for _, r := range table("context/deltas", 77) {
		tag, a, b := r["model_or_test"], r["A"], r["B"]
		x, y := losses[tag+"/"+a], losses[tag+"/"+b]
		if tag == "last55" {
			x, y = losses[a+"/last55"], losses[b+"/last55"]
		}
		require(len(x) == len(y) && len(x) > 0, "paired length mismatch")
		d := make([]float64, len(x))
		for i := range x {
			d[i] = x[i] - y[i]
		}
		block := 1
		if len(d) == 2048 {
			block = 8
		}
		if a == "swap7" || a == "swap31" {
			for i := range 1024 {
				d[i] = (d[i] + d[i+1024]) / 2
			}
			d = d[:1024]
		}
		v, l, h := interval(d, block)
		for i, k := range []string{"NLL_A_minus_B", "lo", "hi", "PPL_change_pct"} {
			z := []float64{v, l, h, 100 * math.Expm1(v)}[i]
			r.verify(k, z)
			p.value("context", k, a+" − "+b, tag, "", z, rescored)
		}
	}
}

func (p *report) paired() {
	x, y := obs[[][2]float64](p, "hundred/paired"), obs[[][2]float64](p, "merged/paired")
	require(len(x) == 128 && len(y) == 128, "expected 128 windows")
	rng := seeded(45)
	for j, label := range []string{"正解率", "NLL"} {
		a, b, d := make([]float64, 128), make([]float64, 128), make([]float64, 128)
		for i := range x {
			a[i], b[i] = x[i][j]/63, y[i][j]/63
			if j == 0 {
				a[i] *= 100
				b[i] *= 100
			}
			d[i] = b[i] - a[i]
		}
		bootstrap := make([]float64, 5000)
		for i := range bootstrap {
			for range 128 {
				bootstrap[i] += d[int(rng.uniform()*128)] / 128
			}
		}
		sort.Float64s(bootstrap)
		for i, name := range []string{"100M", "45M", "差", "差の下限", "差の上限"} {
			v := []float64{mean(a), mean(b), mean(d), bootstrap[125], bootstrap[4874]}[i]
			p.value("paired", label, fmt.Sprintf("%d区間", len(x)), name, "", v, rescored)
		}
	}
}

// Random exposes the historical sampling conventions to corpus generators.
type Random = stream

func NewRandom(seed int) *Random                 { return seeded(seed) }
func (r *stream) Below(n int) int                { return r.below(n) }
func (r *stream) Uniform() float64               { return r.uniform() }
func (r *stream) Sample(pool []int, k int) []int { return r.sample(pool, k) }
