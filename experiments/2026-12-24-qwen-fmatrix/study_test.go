//go:build qwf

package main

import (
	"bytes"
	"math"
	"math/bits"
	"math/rand/v2"
	"slices"
	"testing"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

func TestFixedProbes(t *testing.T) { questionLists() }
func TestQFCCodecs(t *testing.T) {
	const m, k = 128, 64
	rnd := rand.New(rand.NewPCG(17, 37))
	sc := make([]byte, m*k/q.G*4)
	for j := range len(sc) / 4 {
		q.LE.PutUint32(sc[4*j:], uint32(117+j%6)<<23|uint32(j%2)<<31|rnd.Uint32()&0x7fffff)
	}
	for shape := 0; shape < 5; shape++ {
		a := make([]int8, m*k)
		for i := range a {
			switch shape {
			case 0:
				a[i] = int8(rnd.IntN(16)) - 8
			case 1:
				a[i] = -8
			case 2:
				a[i] = 7
			case 3:
				if i%47 == 0 {
					a[i] = -3
				}
			}
		}
		raw := make([]byte, m*k/2)
		storeCodes(raw, a, m, k)
		if !slices.Equal(a, codes(raw, m, k)) {
			t.Fatal("VC4 mismatch")
		}
		for mode := range names {
			if mode == flat4 || mode == literal4 {
				continue
			}
			p := packDigits(mode, a, m, k, sc)
			b := unpackDigits(mode, p, m, k, sc)
			if !slices.Equal(a, b) {
				t.Fatalf("shape %d mode %s", shape, names[mode])
			}
		}
	}
}
func TestEnumeration(t *testing.T) {
	rnd := rand.New(rand.NewPCG(13, 53))
	var w rankWriter
	var masks []uint32
	for n := 0; n <= 32; n++ {
		for j := range 96 {
			u := rnd.Uint32() & uint32(1<<n-1)
			if j == 0 {
				u = 0
			}
			if j == 1 {
				u = uint32(1<<n - 1)
			}
			masks = append(masks, u)
			cnt := 0
			var rank uint32
			for q := u; q != 0; q &= q - 1 {
				cnt++
				rank += combos[bits.TrailingZeros32(q)][cnt]
			}
			w.rank(rank, combos[n][cnt])
		}
	}
	if w.n > 0 {
		w.p = append(w.p, byte(w.buf))
	}
	r := rankReader{p: w.p}
	for i, u := range masks {
		if got := r.mask(i/96, bits.OnesCount32(u)); got != u {
			t.Fatalf("mask %08x got %08x", u, got)
		}
	}
	if len(r.p) != 0 || r.buf != 0 {
		t.Fatal("rank trailer")
	}
}
func TestScaleFiles(t *testing.T) {
	const m, k = 128, 896
	sc := make([]byte, m*k/q.G*4)
	for i := range len(sc) / 4 {
		v := math.Float32bits(float32(1+i%37) / float32(1+i))
		if i%2 != 0 {
			v |= 1 << 31
		}
		q.LE.PutUint32(sc[4*i:], v)
	}
	got := make([]byte, len(sc))
	for i, p := range scaleCandidates(sc, k) {
		recoverScales(got, append([]byte{byte(i)}, p...), k)
		if !bytes.Equal(got, sc) {
			t.Fatalf("predictor %d", i)
		}
	}
	for _, c := range settings() {
		data := slices.Clone(sc)
		for j := 0; j < len(data); j += 4 {
			f := c.Fraction
			if j%100 < c.Percent {
				f = 7
			}
			q.LE.PutUint32(data[j:], nearestBits(q.LE.Uint32(sc[j:]), f))
		}
		result := archiveResult{}
		p := packScaledTrial(data, m, k, c, &result)
		unpackScaledTrial(got, p, m, k, c.Percent > 0)
		if !bytes.Equal(data, got) {
			t.Fatal(c.label())
		}
		if c.Percent > 0 && result.Corrections == 0 {
			t.Fatal("missed sparse corrections")
		}
	}
}
func TestScaleRoundingTies(t *testing.T) {
	for _, sign := range []uint32{0, 1 << 31} {
		for n := 2; n <= 7; n++ {
			step := uint32(1 << (23 - n))
			one := math.Float32bits(1) | sign
			if nearestBits(one+step/2, n) != one || nearestBits(one+step+step/2, n) != one+2*step {
				t.Fatal("tie handling", n)
			}
		}
	}
}
func TestRankingIgnoresZerosAndBreaksTies(t *testing.T) {
	a := make([]int8, q.G)
	copy(a, []int8{0, -1, 1, 2, -2})
	sc := q.LE.AppendUint32(nil, math.Float32bits(-1))
	rank, n := rankDigits(a, sc, nil, q.G, []int{2500, 5000, 7500})
	if n != 4 || !slices.Equal(rank[:5], []byte{0, 1, 2, 3, 0}) {
		t.Fatal(n, rank)
	}
	norm := make([]float32, q.G)
	copy(norm, []float32{0, 2, 1, 2, .1})
	rank, n = rankDigits(a, sc, norm, q.G, []int{2500})
	if n != 4 || rank[4] != 1 {
		t.Fatal("activation", rank)
	}
}
func TestAcceptanceBoundaries(t *testing.T) {
	b := metric{N: 100}
	s := metric{N: 100, Match: 99, NLL: .01, KL: .002}
	if !acceptance(b, s) {
		t.Fatal("inclusive thresholds")
	}
	s.Match--
	if acceptance(b, s) {
		t.Fatal("agreement")
	}
	s.Match++
	s.KL = .00201
	if acceptance(b, s) {
		t.Fatal("KL")
	}
	s.KL = .002
	s.NLL = .01001
	if acceptance(b, s) {
		t.Fatal("NLL")
	}
}

func TestLiteralAcrossBlocks(t *testing.T) {
	const m, k = 128, 96
	const width = k / q.G
	tensor := q.Tensor{Key: q.Emb, Rows: 2 * m, Cols: k, Off: 64, Scales: 64 + m*k}
	for _, narrow := range []bool{false, true} {
		model := make([]byte, tensor.Scales+2*m*width*4)
		x := make([]int8, 2*m*k)
		sc := model[tensor.Scales:]
		refs := make([]uint32, 2*m*width)
		for r := 0; r < 2*m; r++ {
			for j := 0; j < k; j++ {
				x[r*k+j] = int8((r*7+j*11)%16) - 8
			}
			for col := range width {
				g := r*width + col
				v := math.Float32bits(float32(1+g%101) / 37)
				if narrow {
					v = nearestBits(v, 7)
				}
				if r >= m && !(r%7 == 0 && col == 2) {
					src := r - 1
					if r%11 == 0 {
						src = 3
					}
					refs[g] = uint32(src + 1)
					copy(x[g*q.G:][:q.G], x[src*k+col*q.G:][:q.G])
					if !(r%5 == 0 && col == 1) {
						v = q.LE.Uint32(sc[4*(src*width+col):])
						refs[g] |= sameScale
					}
				}
				q.LE.PutUint32(sc[4*g:], v)
			}
		}
		raw := model[tensor.Off:tensor.Scales]
		storeCodes(raw, x, 2*m, k)
		part := sc[m*width*4:]
		var rec archiveResult
		v, p := packLiteral(m, m, k, raw[m*k/2:], part, refs, make([]byte, m*k/2), autoScales(part, k), &rec)
		if p[0] != 3 || rec.ReusedGroups == 0 {
			t.Fatal("did not select references")
		}
		want := slices.Clone(part)
		clear(part)
		clear(raw[m*k/2:])
		got := unpackLiteral(model, tensor, m, m, k, part, p[1:], v)
		if !slices.Equal(got, x[m*k:]) || !bytes.Equal(part, want) {
			t.Fatalf("failed reference reconstruction narrow=%t", narrow)
		}
	}
}
func TestLiteralFlags(t *testing.T) {
	// Exercise whole/split/empty rows, both kinds of reference.
	src := []uint32{0, 0, 1, 1, 2 | sameScale, 2 | sameScale, 1, 3 | sameScale, 0, 1}
	p := encodeRefs(0, 5, 2, src)
	dst := decodeRefs(&p, 0, 5, 2)
	if len(p) != 0 || !slices.Equal(src, dst) {
		t.Fatal("references", dst)
	}
}
