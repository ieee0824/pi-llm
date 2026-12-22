//go:build sarafm

package main

import (
	"bytes"
	"fmt"
	"hash/crc32"
	"path/filepath"
)

// Store the low byte unchanged. Subtract a per-tile base only from
// the high byte, without modifying any bits of the original BF16 scale.
type scaleFormat struct {
	base byte
	bits int
}

func scaleRange(v []uint16, minBits int) scaleFormat {
	lo, hi := 255, 0
	for _, x := range v {
		lo = min(lo, int(x>>8))
		hi = max(hi, int(x>>8))
	}
	for _, b := range []int{2, 4} {
		if b >= minBits && hi-lo < 1<<b && len(v)%(8/b) == 0 && len(v) > 0 {
			return scaleFormat{byte(lo), b}
		}
	}
	return scaleFormat{0, 8}
}

func (c scaleFormat) encode(v []uint16) []byte {
	n := len(v)
	packed := make([]byte, n+n*c.bits/8)
	for i, x := range v {
		packed[i] = byte(x)
		offset := int(x>>8) - int(c.base)
		require(offset >= 0 && offset < 1<<c.bits, "scale out of range")
		packed[n+i*c.bits/8] |= byte(offset) << (i * c.bits % 8)
	}
	return packed
}

func (c scaleFormat) decode(data []byte, n int) []byte {
	b := make([]byte, 2*n)
	copy(b[:n], data[:n])
	for i := 0; i < n; i++ {
		v := data[n+i*c.bits/8] >> (i * c.bits % 8)
		b[n+i] = c.base + v&byte((1<<c.bits)-1)
	}
	return b
}

type scalePlan struct {
	bits, low, high, sizes, checked int
	widths                          [9]int
	crc                             uint32
}

func (p *scalePlan) visit(f pieceAt, q logical, raw []byte, expected uint32) {
	format := scaleRange(q.peaks, p.bits)
	b := format.encode(q.peaks)
	round := format.decode(b, len(q.peaks))
	require(bytes.Equal(raw, round), "scale mismatch")
	h := crc32.Update(crc32.ChecksumIEEE(q.codes), crc32.IEEETable, round)
	require(h == expected, "wrong tile CRC")
	p.crc = crc32.Update(p.crc, crc32.IEEETable, le.AppendUint32(nil, h))
	p.widths[format.bits]++
	p.sizes += len(b)
	p.checked += len(q.peaks)
	n := len(q.codes) / 2
	unit := q.k * 8
	capacity := f.size - (packAlign(int(f.pos)) - int(f.pos)) - len(b)
	require(capacity >= 0, "scale buffer cannot fit")
	spill := n - min(n, capacity/unit*unit)
	if p.low+spill <= packLowLimit {
		p.low += spill
	} else {
		p.high += spill
	}
}

func inspectScaleLayouts(args []string) {
	require(len(args) > 0, "dev-scales MODEL.SFM ...")
	for _, file := range args {
		a := loadArchive(file, root, 0)
		plans := []scalePlan{{bits: 8}, {bits: 4}, {bits: 2}}
		for i := range plans {
			plans[i].low = packAlign(int(a.bytes))
		}
		for l := 0; l <= 24; l++ {
			for _, key := range layerKeys(l) {
				for _, f := range a.frames[key] {
					g := f.g
					if g < 0 {
						g = f.a.k
					}
					require(g > 0, "bad group")
					q := unentropy(a.read(f), f.a.m, f.a.k, g)
					b := make([]byte, 2*len(q.peaks))
					for i, x := range q.peaks {
						b[i], b[i+len(q.peaks)] = byte(x), byte(x>>8)
					}
					h := crc32.Update(crc32.ChecksumIEEE(q.codes), crc32.IEEETable, b)
					for i := range plans {
						plans[i].visit(f, q, b, h)
					}
				}
			}
		}
		a.close()
		for i, p := range plans {
			require(p.widths[2]+p.widths[4]+p.widths[8] == 265, "bad frame count")
			fmt.Printf("model=%s variant=%c tiles2=%d tiles4=%d tiles8=%d scales=%d arrays=%d low=%d high=%d room=%d fits=%t tile_crcs=%08x\n",
				filepath.Base(file), 'A'+i, p.widths[2], p.widths[4], p.widths[8], p.checked, p.sizes, p.low, p.high, packHighLimit-p.high, p.high <= packHighLimit, p.crc)
		}
	}
}

func init() { actions["dev-scales"] = inspectScaleLayouts }
