//go:build sarafm

package main

import (
	"bytes"
	"fmt"
)

// An SFM2 stream has no encoded restart markers. A seek point consists
// of the next input byte and the normalized decoder state just before
// the next row. No padding or stream changes are needed.
type devANS struct {
	codes      [prob]uint32
	raw        bool
	pos, state uint32
}

func (r *devANS) start(data []byte) {
	count := int(le.Uint16(data))
	require(count <= 256 && 2+3*count <= len(data), "bad ANS table")
	r.pos, r.state, r.raw = 2, 0, count == 0
	if r.raw {
		return
	}
	var at uint32
	for range count {
		f := uint32(le.Uint16(data[r.pos+1:]))
		require(f > 0 && at+f <= prob, "invalid frequencies")
		for i := range f {
			r.codes[at+i] = f<<12 | i
		}
		at += f
		r.pos += 3
	}
	require(at == prob && int(r.pos)+4 <= len(data), "invalid cumulative frequency")
	r.state = le.Uint32(data[r.pos:])
	r.pos += 4
	require(lower <= r.state && r.state < lower<<8, "invalid initial state")
}

func (r *devANS) skip(data []byte, n int) {
	require(n >= 0, "negative skip")
	if r.raw {
		require(n <= len(data)-int(r.pos), "short raw stream")
		r.pos += uint32(n)
		return
	}
	x, p := r.state, r.pos
	for range n {
		u := r.codes[x&(prob-1)]
		x = (u>>12)*(x>>12) + (u & (prob - 1))
		for x < lower {
			x = x<<8 | uint32(data[p])
			p++
		}
	}
	require(x >= lower && x < lower<<8, "bad ANS state")
	r.state, r.pos = x, p
}

// The older parallel decoder expects offsets relative to the end of
// the frequency table and initial state, unlike the per-row index.
func devMidpoint(data []byte, size int) (uint32, uint32) {
	require(size > 0 && size%2 == 0, "odd tile")
	var r devANS
	r.start(data)
	if r.raw {
		return 0, 0
	}
	begin := r.pos
	r.skip(data, size/2)
	return r.pos - begin, r.state
}

const devEmbedStep = 16

func devEmbedIndex(out *bytes.Buffer, b []byte, f pieceAt) {
	t := f.a
	require(t.m == 4096 && t.k == 1280 && t.col == 0 && t.row%4096 == 0, "unexpected embedding shape")
	g := f.g
	if g < 0 {
		g = t.k
	}
	stride := (t.k + g - 1) / g
	var r devANS
	fmt.Fprintln(out, "[")
	begin := 0
	for _, width := range []int{t.k, stride, stride} {
		data := b[begin:]
		r.start(data)
		fmt.Fprintf(out, "(%d,[", begin)
		for row := 0; row < t.m; row += devEmbedStep {
			fmt.Fprintf(out, "(%d,%d),", r.pos, r.state)
			r.skip(data, width*devEmbedStep)
		}
		require(r.raw || r.state == lower, "bad embedding stream end")
		begin += int(r.pos)
		fmt.Fprintln(out, "]),")
	}
	require(begin == len(b), "trailing embedding data")
	fmt.Fprintln(out, "],")
}
