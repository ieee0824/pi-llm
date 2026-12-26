//go:build qwf

package main

import (
	"fmatrix"
	"math/bits"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// The base represents the centered residue mod 2^b. The correction is
// the remaining quotient mod 2^(4-b); addition is on the signed 4-bit ring.
// In particular, at b=3 the presence of a correction determines its value.
func splitMod(x int8, b int) (uint32, uint32) {
	k := 1 << b
	lo := (int(x) + k/2) & (k - 1)
	d := ((int(x) - lo + k/2) >> b) & ((16 >> b) - 1)
	return uint32(lo), uint32(d)
}
func combineMod(lo, d uint32, b int) int8 {
	return int8((int(lo)-(1<<(b-1))+(int(d)<<b)+8)&15) - 8
}

func finishBits(w *rankWriter) []byte {
	if w.n > 0 {
		return append(w.p, byte(w.buf))
	}
	return w.p
}
func exhausted(r *rankReader) { must(len(r.p) == 0 && r.buf == 0 && r.n < 8, "extra bits") }
func takeData(p *[]byte, n int) []byte {
	must(n >= 0 && n <= len(*p), "short data")
	v := (*p)[:n:n]
	*p = (*p)[n:]
	return v
}

// Direct 2/3-bit storage. Matchable tiles in each page are batched by
// population for PackMatched, then re-interleaved in source order. The
// 1-bit tile flag replaces 17 per-count row lists in the serialized file.
func fixedPack(a []int8, b int, match bool) ([]byte, parts) {
	must(len(a)%128 == 0, "short fixed tile")
	n := len(a) / 128
	var flags []byte
	if match {
		flags = make([]byte, (n+7)/8)
	}
	base := rankWriter{p: make([]byte, 0, len(a)*b/8)}
	tail := rankWriter{p: make([]byte, 0, len(a)*(4-b)/8)}
	var byCount [17]struct {
		rows []int
		cols []byte
	}
	matched := 0
	for t := range n {
		var corr [128]uint32
		var idx [128]byte
		d := 0
		for j, x := range a[t*128:][:128] {
			lo, c := splitMod(x, b)
			base.put(lo, b)
			corr[j] = c
			if c != 0 {
				idx[d] = byte(j)
				d++
			}
		}
		if !match || d > 16 {
			for _, c := range corr {
				tail.put(c, 4-b)
			}
			continue
		}
		flags[t/8] |= 1 << (t & 7)
		set := &byCount[d]
		set.rows = append(set.rows, matched)
		set.cols = append(set.cols, idx[:d]...)
		matched++
		if b == 2 {
			for _, j := range idx[:d] {
				tail.put(corr[j], 2)
			}
		}
	}
	bp, extra := finishBits(&base), finishBits(&tail)
	cost := parts{Base: len(bp), Corrections: len(extra), Matched: matched}
	if !match {
		return append(bp, extra...), cost
	}
	index := make([]byte, 27*matched)
	var spills []uint32
	for d, set := range byCount {
		if len(set.rows) == 0 {
			continue
		}
		selectors, rest := fmatrix.StudyMatched(set.cols, len(set.rows), d)
		for j, i := range set.rows {
			copy(index[i*27:][:27], selectors[j*27:][:27])
		}
		for _, v := range rest {
			spills = append(spills, uint32(set.rows[v>>8])<<8|(v&255))
		}
	}
	position := rankWriter{p: make([]byte, 0, (len(index)+1)/2)}
	for _, v := range index {
		position.put(uint32(v), 4)
	}
	p := append(bp, flags...)
	p = q.LE.AppendUint32(p, uint32(len(spills)))
	for _, s := range spills {
		p = q.LE.AppendUint32(p, s)
	}
	p = append(p, finishBits(&position)...)
	cost.Position = len(p) - len(bp)
	cost.Spills = len(spills)
	return append(p, extra...), cost
}

// Inverse of FMatrix's three index dictionaries. The first bank uses
// j%9, the second adds j/9, the third adds 2*(j/9)+j/81, modulo 9.
func inverseSelector(slot, key int) int {
	bank := slot / 9
	x := (slot%9 - bank*key - (bank/2)*(key/9) + 36) % 9
	col := key*9 + x
	must(col < 128, "bad panel index")
	return col
}

type mask128 [2]uint64

func (m *mask128) mark(i int) {
	must(uint(i) < 128, "invalid column")
	bit := uint64(1) << (i & 63)
	must(m[i>>6]&bit == 0, "duplicate column")
	m[i>>6] |= bit
}
func fixedUnpack(p []byte, n, b int, match bool) []int8 {
	must(n%128 == 0, "short tile")
	base := rankReader{p: takeData(&p, n*b/8)}
	var flags []byte
	var masks []mask128
	if match {
		flags = takeData(&p, (n/128+7)/8)
		total := 0
		for _, v := range flags {
			total += bits.OnesCount8(v)
		}
		masks = make([]mask128, total)
		spills := int(q.LE.Uint32(takeData(&p, 4)))
		for range spills {
			x := q.LE.Uint32(takeData(&p, 4))
			masks[x>>8].mark(int(x & 255))
		}
		rr := rankReader{p: takeData(&p, (27*total+1)/2)}
		for i := range masks {
			for slot := range 27 {
				if key := int(rr.get(4)); key != 15 {
					masks[i].mark(inverseSelector(slot, key))
				}
			}
			must(bits.OnesCount64(masks[i][0])+bits.OnesCount64(masks[i][1]) <= 16, "too many corrections")
		}
		exhausted(&rr)
	}
	tail := rankReader{p: p}
	a := make([]int8, n)
	for t := 0; t < n/128; t++ {
		special := match && flags[t/8]&(1<<(t&7)) != 0
		for j := range 128 {
			var d uint32
			if !special {
				d = tail.get(4 - b)
			} else if masks[0][j/64]&(1<<(j&63)) != 0 {
				d = 1
				if b == 2 {
					d = tail.get(2)
					must(d != 0, "marked zero")
				}
			}
			a[t*128+j] = combineMod(base.get(b), d, b)
		}
		if special {
			masks = masks[1:]
		}
	}
	exhausted(&base)
	exhausted(&tail)
	must(len(masks) == 0, "extra masks")
	return a
}
