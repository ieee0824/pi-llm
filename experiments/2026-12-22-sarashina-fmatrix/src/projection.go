//go:build sarafm

package main

import (
	"bytes"
	"fmatrix"
	"math"
)

// Logical order for codecs, independent of Projection's two-row interleave.
// Codes are biased by 8. For BF16 input, the block maximum is exactly BF16.
type logical struct {
	m, k, width int
	codes       []byte
	peaks       []uint16
}

func blank(m, k, g int) logical {
	return logical{m, k, g, make([]byte, m*k), make([]uint16, m*((k+g-1)/g))}
}
func scale(peak uint16) float32 { return bf(peak) / 7 }

func (q logical) native() []byte {
	out := make([]byte, len(q.codes)/2, len(q.codes)/2+4*len(q.peaks))
	for r := 0; r < q.m; r++ {
		for j := 0; j < q.k; j += 2 {
			i := r*q.k + j
			p := i
			if q.width == 32 {
				p = pairIndex(r, j, q.k)
			}
			out[p/2] = q.codes[i] | q.codes[i+1]<<4
		}
	}
	for _, peak := range q.peaks {
		out = le.AppendUint32(out, math.Float32bits(scale(peak)))
	}
	return out
}

type errorStats struct {
	SSE  float64
	Zero int
}

func project(w []float32, m, k int, group bool) ([]byte, logical, errorStats) {
	layout, g := fmatrix.Q4Row, k
	if group {
		layout, g = fmatrix.Q4Pair32, 32
	}
	p, ok := fmatrix.PackProjection(w, m, k, layout)
	require(ok, "Projection shape %d x %d", m, k)
	native := p.AppendTo(nil)
	q := blank(m, k, g)
	var st errorStats
	row := make([]float32, k)
	for i := 0; i < m; i++ {
		require(p.Row(row, i), "projection row %d", i)
		for j := 0; j < k; j += g {
			base := i*k + j
			var peak uint16
			for l := 0; l < g; l++ {
				v := w[base+l]
				peak = max(peak, uint16(math.Float32bits(v)>>16)&0x7fff)
			}
			q.peaks[base/g] = peak
			s := scale(peak)
			require(math.Float32bits(s) == le.Uint32(native[m*k/2+4*(base/g):]), "scale not reproducible")
			for l := 0; l < g; l++ {
				off := base + l
				if group {
					off = pairIndex(i, j+l, k)
				}
				c := nibble(native, off)
				q.codes[base+l] = c
				if c == 8 {
					st.Zero++
				}
				v := float32(int(c)-8) * s
				if c == 0 || row[j+l] != v {
					panic("coefficient decode mismatch")
				}
				d := float64(w[base+l]) - float64(v)
				st.SSE += d * d
			}
		}
	}
	require(bytes.Equal(native, q.native()), "logical repacking failed")
	return native, q, st
}
