//go:build sarafm

package main

import (
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"slices"
	"testing"
)

func TestDigestAfterHeader(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "digest")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data := []byte("test header|weights")
	if _, e := f.Write(data); e != nil {
		t.Fatal(e)
	}
	for _, off := range []int64{0, 12, int64(len(data))} {
		if _, e := f.Seek(off, 0); e != nil {
			t.Fatal(e)
		}
		n, digest := completeDigest(f)
		if n != int64(len(data)) || digest != fmt.Sprintf("%x", sha256.Sum256(data)) {
			t.Fatalf("digest starts at %d: %d %s", off, n, digest)
		}
	}
}

func TestWholeQuestions(t *testing.T) {
	d := dataset{Tokens: []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, Begin: []int{0, 3, 6, 10}, Positions: []int{1, 2, 3, 4, 6, 7, 9}, Targets: []int{12, 23, 34, 45, 67, 78, 90}, Question: []int{1, 1, 2, 2, 3, 3, 3}}
	parts := batches(d, 7, 4)
	if len(parts) != 2 || !slices.Equal(parts[1].Positions, []int{0, 1, 3}) || !slices.Equal(parts[0].Begin, []int{0, 3, 6}) || !slices.Equal(parts[1].Begin, []int{0, 4}) || !slices.Equal(parts[1].Targets, []int{67, 78, 90}) {
		t.Fatal(parts)
	}
	if !slices.Equal(d.Positions, []int{1, 2, 3, 4, 6, 7, 9}) {
		t.Fatal("mutated source")
	}
}
func TestAttentionMath(t *testing.T) {
	a := architecture{D: 32, H: 4, Head: 8, KV: 2, Theta: 500000, Layers: 1}
	const n = 13
	q, k, v := make([]float32, n*a.D), make([]float32, n*16), make([]float32, n*16)
	for j, x := range [][]float32{q, k, v} {
		for i := range x {
			x[i] = float32(math.Sin(float64(i*(j+3) + j)))
		}
	}
	for _, b := range [][]int{{0, n}, {0, 5, 8, n}} {
		want := a.attend(b, slices.Clone(q), slices.Clone(k), v)
		got := a.fast(b, slices.Clone(q), slices.Clone(k), v)
		for i := range want {
			if !(math.Abs(float64(want[i]-got[i])) < 2e-6) {
				t.Fatalf("mask/position mismatch at %d", i)
			}
		}
	}
	s := newKV(a, n)
	whole := s.cacheAttention(0, slices.Clone(q), slices.Clone(k), v)
	s = newKV(a, n)
	for _, end := range []int{5, 12, 13} {
		step := s.cacheAttention(0, slices.Clone(q[s.used*32:end*32]), slices.Clone(k[s.used*16:end*16]), v[s.used*16:end*16])
		for i, y := range step {
			if !(math.Abs(float64(whole[s.used*32+i]-y)) < 2e-6) {
				t.Fatalf("incremental attention mismatch at %d/%d", end, i)
			}
		}
		s.used = end
	}
}
func TestBudget(t *testing.T) {
	d := []decision{{[]string{"a"}, []option{{512, 100, 3}, {32, 1124, 0}, {128, 612, 2}}}, {[]string{"b"}, []option{{32, 1062, 0}, {512, 38, 10}, {128, 550, 5}}}}
	for limit := 138; limit <= 2186; limit += 512 {
		p := choose(d, limit)
		want := math.Inf(1)
		got := math.Inf(1)
		for _, x := range d[0].opts {
			for _, y := range d[1].opts {
				if x.size+y.size <= limit {
					want = min(want, x.loss+y.loss)
					if x.g == p["a"] && y.g == p["b"] {
						got = x.loss + y.loss
					}
				}
			}
		}
		if got != want {
			t.Fatalf("budget %d %+v %.4f %.4f", limit, p, got, want)
		}
	}
}
func TestStrips(t *testing.T) {
	for _, g := range []int{32, 256, 320, 512, 768, -1} {
		const m, k = 67, 1280
		width := g
		if width < 0 {
			width = k
		}
		q := blank(m, k, width)
		for i := range q.codes {
			q.codes[i] = byte((i*3+i/k)%15 + 1)
		}
		for i := range q.peaks {
			q.peaks[i] = asBF16(float32(i%147+1) / 243)
		}
		s := scratch{make([]byte, m*k), make([]byte, len(q.peaks)), make([]byte, len(q.peaks)), make([]float32, k*stripRows)}
		var floats []float32
		s.expand(entropy(q), tile{7, 128, m, k}, g, func(a tile, x []float32) {
			if a.row != 7+len(floats)/k || a.col != 128 || a.m > stripRows {
				t.Fatal(a)
			}
			floats = append(floats, x...)
		})
		if !slices.Equal(q.floats(), floats) {
			t.Fatalf("width %d", g)
		}
	}
}
func TestKL(t *testing.T) {
	gold := teacher([]float32{1, 2, 3}, 3)
	best, _, kl := gold.row(0, []float32{1, 2, 3})
	if best != 2 || kl > 1e-6 {
		t.Fatal(best, kl)
	}
	_, _, kl = gold.row(0, []float32{3, 2, 1})
	if math.Abs(kl-1.150420765) > 1e-6 {
		t.Fatal(kl)
	}
}

func TestPaired(t *testing.T) {
	a := results{per: []obsCount{{n: 1, nll: 4}, {n: 3, nll: 6}}}
	b := results{per: []obsCount{{n: 1, nll: 3}, {n: 3, nll: 3}}}
	ref := results{per: []obsCount{{n: 1, nll: 2}, {n: 3, nll: 0}}}
	d := comparePairs(a, b, a, ref, 100)
	low, high := percentiles(d.nll)
	rl, rh := percentiles(d.recovery)
	if d.wins != 2 || d.losses != 0 || low != 1 || high != 1 || rl != 50 || rh != 50 || !math.IsNaN(coef(2, 3, 1)) {
		t.Fatal(low, high, rl, rh)
	}
}

func TestHeadTangent(t *testing.T) {
	const v = tileSize * 2
	raw, other := make([]float32, 2*v), make([]float32, 2*v)
	for i := range raw {
		raw[i] = float32(math.Cos(float64(i)))
		other[i] = raw[i] + float32(i%5)*0.125
	}
	ref := teacher(raw, v)
	p := heads(ref, v, map[int][]float32{32: raw, 512: other})
	at, sum := p.evaluate(plan{"*": 32}, 2)
	change := plan{"*": 32, bucket(head, 1): 512}
	delta, _ := p.evaluate(change, 2)
	mix := slices.Clone(raw)
	for i := range 2 {
		copy(mix[i*v+tileSize:(i+1)*v], other[i*v+tileSize:(i+1)*v])
	}
	exactKL, _ := ref.compare(mix, []int{0, 1})
	if math.Abs(delta-exactKL) > 1e-9 || math.Abs(at) > 1e-9 || delta-at > p[1][512].tangent(sum)-p[1][32].tangent(sum)+1e-9 {
		t.Fatal(at, delta, exactKL)
	}
}

func TestUnigramSpaceAndBytes(t *testing.T) {
	m := textModel{
		vocab: &vocab{names: []string{"星", "▁", "月", "星▁月", "<0x0A>"},
			normal: map[string]piece{"星": {0, -3}, "▁": {1, -2}, "月": {2, -3}, "星▁月": {3, -5}}, longest: 9},
		unk: -20, escape: map[int]byte{4: '\n'},
	}
	m.bytes['\n'] = 4
	ids := m.text("星 月\n 月")
	if !slices.Equal(ids, []int{3, 4, 1, 2}) || m.decoded(ids) != "星 月\n 月" {
		t.Fatal(ids)
	}
}

func TestCacheBindsData(t *testing.T) {
	a := dataset{Tokens: []int{1, 2}, Positions: []int{1}, Targets: []int{3}, Question: []int{1}, Begin: []int{0, 2}}
	key := cacheKey(a, 5)
	if slices.Equal(key, cacheKey(a, 6)) {
		t.Fatal("vocabulary was ignored")
	}
	a.Targets[0] = 4
	if slices.Equal(key, cacheKey(a, 5)) {
		t.Fatal("labels were ignored")
	}
}

func TestBatchedKVBoundaries(t *testing.T) {
	a := architecture{D: 8, H: 2, Head: 4, KV: 1, Theta: 500000, Layers: 1}
	const n = 139
	q, k, v := make([]float32, n*8), make([]float32, n*4), make([]float32, n*4)
	for j, b := range [][]float32{q, k, v} {
		for i := range b {
			b[i] = float32(math.Sin(float64(i + 3*j)))
		}
	}
	s := newKV(a, n)
	joined := s.batchedAttention([]int{0, 131, n}, slices.Clone(q), slices.Clone(k), v)
	one := s.batchedAttention([]int{0, 131}, q[:131*8], k[:131*4], v[:131*4])
	two := s.batchedAttention([]int{0, n - 131}, q[131*8:], k[131*4:], v[131*4:])
	if !slices.Equal(joined, append(one, two...)) {
		t.Fatal("KV state leaked between questions")
	}
}
