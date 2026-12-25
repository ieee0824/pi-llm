//go:build qwact

package main

import (
	"fmt"
	"math"
	"math/rand/v2"
)

// Three independently rounded values fit in two unsigned mul24 inputs.
// Accumulation is explicitly modulo 2^32. No signed-overflow assumptions.
func distribute(a, b, c int) (uint32, uint32) {
	v := 128 - (b & 63)
	u := v + (b >> 6) + 2
	if u < 3 || u > 193 || v < 65 || v > 128 || 64*u-65*v != b {
		panic("split")
	}
	p, q := uint32(a+(u<<16)), uint32(c+(v<<16))
	if p == 0 || q == 0 || p>>24 != 0 || q>>24 != 0 {
		panic("mul24 range")
	}
	return p, q
}

// The magic constant is even, so half-way cases use ties-to-even. ARM's
// unsigned right shift suffices as the high bits are discarded by <<16.
func magicInputs(a, b, c float32) (uint32, uint32) {
	ma := math.Float32bits(float32(12582912) + a)
	mb := math.Float32bits(float32(12583040) + b)
	mc := math.Float32bits(float32(12582912) + c)
	v := uint32(0xb540) - (mb & 63)
	u := v + (mb >> 6)
	return ma + (u << 16), mc + (v << 16)
}

func split3(x, y uint32) [3]int {
	hi := uint32(int16(x >> 16))
	lo := uint32(int16(y >> 16))
	return [3]int{int(int16(x ^ 0x8000)), int(int16(((hi - lo) << 6) - lo)), int(int16(y ^ 0x8000))}
}

func check3() {
	var extrema int
	for b := -4095; b <= 4095; b++ {
		for _, a := range []int{-4095, 4095} {
			for _, c := range []int{-4095, 4095} {
				p, q := distribute(a, b, c)
				pc, qc := magicInputs(float32(a), float32(b), float32(c))
				if pc != p || qc != q {
					panic("magic endpoints")
				}
				for w := -8; w <= 7; w++ {
					got := split3(32768+p*uint32(w), 32768+q*uint32(w))
					if got != [3]int{a * w, b * w, c * w} {
						panic("extrema")
					}
					extrema++
				}
			}
		}
	}
	// Include all ties, both signs and all three pack paths.
	for j := -8189; j <= 8189; j += 2 {
		x := float32(j) / 2
		z := int(math.RoundToEven(float64(x)))
		u, v := magicInputs(x, -x, x)
		p, q := distribute(z, -z, z)
		if p != u || q != v {
			panic("ties")
		}
	}
	gen := rand.New(rand.NewPCG(605, 64))
	const total = 100000
	var peak int
	for trial := range total {
		var z [3][32]int
		for a := range 3 {
			var x [32]float32
			for j := range x {
				if j == 0 || trial%3 != 0 || gen.IntN(100) < 6 {
					x[j] = float32(gen.NormFloat64())
				}
			}
			var step float32
			z[a], step = qSigned("l1", x[:], false, 0)
			if step <= 0 {
				panic("step")
			}
		}
		var ref [3]int
		var sumP, sumQ, nP, nQ uint32
		for j := range 32 {
			p, q := distribute(z[0][j], z[1][j], z[2][j])
			code := uint32(gen.IntN(16))
			sumP += p * code
			sumQ += q * code
			nP += p
			nQ += q
			for a := range 3 {
				ref[a] += z[a][j] * (int(code) - 8)
			}
		}
		got := split3(sumP+(0x8000-8*nP), sumQ+(0x8000-8*nQ))
		if ref != got {
			panic("integer mismatch")
		}
		for _, v := range got {
			peak = max(peak, v, -v)
		}
	}
	fmt.Printf("3in2 endpoints=%d ties=%d groups=%d max_random_abs=%d exact\n", extrema, 8190, total, peak)
}
