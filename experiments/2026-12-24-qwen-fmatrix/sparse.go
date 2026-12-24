//go:build qwf

package main

import (
	"fmatrix"
	"fmatrix/lowbit"
	"math/bits"
	"slices"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

func packOfficial(mode int, a []int8, m, k int) []byte {
	if mode == fmANS {
		l, err := lowbit.PackLeft(a, m, k, 4)
		check(err)
		e, err := l.Compress()
		check(err)
		x := make([]int8, k)
		for j := range x {
			x[j] = int8((j*119+53)%255 - 127)
		}
		y := make([]int32, m)
		check(e.MulVec(y, x, make([]int8, e.WorkBytes())))
		for r := range m {
			var v int32
			for j, w := range a[r*k:][:k] {
				v += int32(w) * int32(x[j])
			}
			must(y[r] == v, "FMatrix rANS dot mismatch")
		}
		p := e.StudyExport()
		must(int64(len(p)) == e.Bytes()+4, "unexpected EntropyLeft size")
		return p
	}
	// FMatrix's byte sparse encoders accept only non-negative values.
	// Reinterpret each signed nibble without bias so 0 stays zero.
	x := make([]float32, m*k)
	for i, v := range a {
		x[i] = float32(byte(v) & 15)
	}
	zero := make([]float32, k)
	dst := make([]float32, len(x))
	var p []byte
	if mode == csr {
		z, ok := fmatrix.PackCSRBytes(x, zero, m, k, 1)
		must(ok, "PackCSRBytes")
		p = z.AppendTo(nil)[:z.LeftBytes()]
		z.Unpack(dst, zero)
	} else {
		z, ok := fmatrix.PackTileBytes(x, zero, m, k, 1, 128, false)
		must(ok, "PackTileBytes")
		p = z.AppendTo(nil)[:z.LeftBytes()]
		z.Unpack(dst, zero)
	}
	must(slices.Equal(x, dst), "FMatrix unpack")
	return p
}

func unpackOfficial(mode int, p []byte, m, k int) []int8 {
	if mode == fmANS {
		a, e := lowbit.StudyImport(p, m, k)
		check(e)
		return a
	}
	a := make([]int8, m*k)
	put := func(i int, b byte) {
		must(b != 0 && b <= 15 && a[i] == 0, "bad sparse entry")
		a[i] = int8(b<<4) >> 4
	}
	if mode == csr {
		ptr := func(r int) int { return int(q.LE.Uint32(p[r*4:])) }
		n := ptr(m)
		off := 4 * (m + 1)
		must(ptr(0) == 0 && n <= m*k && len(p) == off+((3*n+3)&^3), "bad CSR size")
		for r := range m {
			prev := -1
			must(ptr(r) <= ptr(r+1) && ptr(r+1) <= n, "bad CSR start")
			for j := ptr(r); j < ptr(r+1); j++ {
				col := int(q.LE.Uint16(p[off+j*2:]))
				must(col > prev && col < k, "bad CSR column")
				put(r*k+col, p[off+2*n+j])
				prev = col
			}
		}
		return a
	}
	unpackTiles(p, m, k, put)
	return a
}
func unpackTiles(p []byte, m, k int, put func(int, byte)) {
	must(q.LE.Uint32(p) == 128 && int(q.LE.Uint32(p[4:]))*2+12 == len(p) && q.LE.Uint32(p[8:]) == 0, "bad tile")
	p = p[12:]
	for r := 0; r < m; r += 128 {
		for j := range k {
			n := int(q.LE.Uint16(p))
			p = p[2:]
			must(n <= 128, "bad tile count")
			for range n {
				must(p[0] < 128, "bad tile row")
				put((r+int(p[0]))*k+j, p[1])
				p = p[2:]
			}
		}
	}
	must(len(p) == 0, "tile trailer")
}

// Keep one continuous nibble stream for values. The hybrid stores a bit
// per group to distinguish dense 4-bit data from a mask + nonzero nibbles.
func packMask(a []int8, adaptive bool) []byte {
	var flags []byte
	if adaptive {
		flags = make([]byte, (len(a)/q.G+7)/8)
	}
	masks := make([]byte, 0, len(a)/8)
	digits := make([]byte, len(a)/2)
	n := 0
	for g := 0; g < len(a)/q.G; g++ {
		x := a[g*q.G:][:q.G]
		var mask uint32
		for i, v := range x {
			if v != 0 {
				mask |= 1 << i
			}
		}
		if adaptive && bits.OnesCount32(mask) >= 24 {
			mask = ^uint32(0)
		} else {
			if adaptive {
				flags[g/8] |= 1 << (g % 8)
			}
			masks = q.LE.AppendUint32(masks, mask)
		}
		for mask != 0 {
			j := bits.TrailingZeros32(mask)
			digits[n/2] |= byte(x[j]+8) << (4 * (n % 2))
			n++
			mask &= mask - 1
		}
	}
	p := make([]byte, 0, 4+len(flags)+len(masks)+(n+1)/2)
	p = q.LE.AppendUint32(p, uint32(len(masks)))
	p = append(p, flags...)
	p = append(p, masks...)
	return append(p, digits[:(n+1)/2]...)
}

func unpackMask(p []byte, size int, adaptive bool) []int8 {
	n := int(q.LE.Uint32(p))
	p = p[4:]
	var flags []byte
	if adaptive {
		f := (size/q.G + 7) / 8
		flags, p = p[:f], p[f:]
	}
	masks, values := p[:n], p[n:]
	a := make([]int8, size)
	j := 0
	for g := range size / q.G {
		mask := ^uint32(0)
		if !adaptive || flags[g/8]&(1<<(g%8)) != 0 {
			mask = q.LE.Uint32(masks)
			masks = masks[4:]
		}
		for mask != 0 {
			i := bits.TrailingZeros32(mask)
			a[g*q.G+i] = int8((values[j/2]>>(4*(j%2)))&15) - 8
			j++
			mask &= mask - 1
		}
	}
	must(len(masks) == 0 && (j+1)/2 == len(values), "bad sparse size")
	return a
}
