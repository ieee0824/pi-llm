//go:build sarafm

package main

import (
	"bytes"
	"fmt"
	"hash"
	"hash/crc32"
)

// Host reference, completely independent of the ARM routine and the Rust
// interval checks. Nothing packed here is written into MODEL.SFM. The
// firmware gets only a checksum and a size budget, never a second model.
const (
	packLowLimit  = 296 << 20
	packHighLimit = 60 << 20
)

type packDigest struct {
	crc                                                hash.Hash32
	low, high, frames, plain, codes, scaleBytes, spill int
	invalid, direct                                    bool
	minBits                                            int
	formats                                            [339]scaleFormat
	// Only the opt-in simulator entry point materializes the two RAM
	// banks. Normal builds continue to emit just the verification digest.
	emit func(head, tail int, first, rest, scales []byte)
}

func packAlign(n int) int { return (n + 63) &^ 63 }
func newPackDigest(length int) *packDigest {
	return &packDigest{crc: crc32.NewIEEE(), low: packAlign(length)}
}
func (d *packDigest) skip(b []byte) {
	d.crc.Write(b)
	d.plain++
}
func packCodes(dst, src []byte) bool {
	if len(src)%8 != 0 || 2*len(dst) != len(src) {
		return false
	}
	bad := byte(0)
	for i := 0; i < len(src); i += 8 {
		for j := 0; j < 4; j++ {
			a, b := src[i+j], src[i+j+4]
			bad |= a | b
			dst[i/2+j] = a | (b << 4)
		}
	}
	return bad < 16
}

// Each group of 16 rows belongs to one QPU vector. For a group of
// eight columns, all sixteen words lie in one consecutive 64-byte span.
func pack16(dst, src []byte, m, k int) bool {
	if m <= 0 || m%16 != 0 || k <= 0 || k%8 != 0 || len(src) != m*k || len(dst)*2 != len(src) {
		return false
	}
	bad := byte(0)
	for row := 0; row < m; row++ {
		start := (row/16)*8*k + (row%16)*4
		for col := 0; col < k; col += 8 {
			p := row*k + col
			off := start + (col/8)*64
			for lane := 0; lane < 4; lane++ {
				a, b := src[p+lane], src[p+lane+4]
				bad |= a | b
				dst[off+lane] = a | (b << 4)
			}
		}
	}
	return bad < 16
}
func (d *packDigest) frame(f pieceAt, q logical) {
	n, scales := len(q.codes)/2, len(q.peaks)
	pos := int(f.pos)
	sz := 2 * scales
	var packed []byte
	if d.minBits != 0 {
		format := scaleRange(q.peaks, d.minBits)
		d.formats[d.frames+d.plain] = format
		d.crc.Write([]byte{format.base, byte(format.bits)})
		packed = format.encode(q.peaks)
		sz = len(packed)
	}
	inside := min(n, (f.size-(packAlign(pos)-pos)-sz)&^63)
	// The first span never touches a header or a neighbouring tile.
	// A spill is entirely in one of two RAM banks, never in the kernel gap.
	if inside < 0 || n%64 != 0 {
		d.invalid = true
		return
	}
	if d.direct {
		if q.k == 0 {
			d.invalid = true
			return
		}
		inside -= inside % (q.k * 8)
	}
	more := n - inside
	tail := d.low
	if d.low+more <= packLowLimit {
		d.low += more
	} else {
		tail = packLowLimit + d.high
		d.high += more
	}
	buf := make([]byte, n+sz)
	if (d.direct && !pack16(buf[:n], q.codes, q.m, q.k)) || (!d.direct && !packCodes(buf[:n], q.codes)) {
		d.invalid = true
		return
	}
	if d.minBits != 0 {
		copy(buf[n:], packed)
	} else {
		for i, scale := range q.peaks {
			buf[n+i] = byte(scale)
			buf[n+scales+i] = byte(scale >> 8)
		}
	}
	d.crc.Write(buf)
	if d.emit != nil && d.low <= packLowLimit && d.high <= packHighLimit {
		d.emit(packAlign(pos), tail, buf[:inside], buf[inside:n], buf[n:])
	}
	d.codes += 2 * n
	d.scaleBytes += sz
	d.spill += more
	d.frames++
}
func (d *packDigest) fits() bool {
	return !d.invalid && d.frames == 265 && d.plain == 74 && d.low <= packLowLimit && d.high <= packHighLimit
}

func (d *packDigest) finish(idx *bytes.Buffer) {
	ok := d.fits()
	if d.minBits != 0 {
		fmt.Fprintln(idx, `#[cfg(feature = "scale-bits")]`)
		fmt.Fprintln(idx, "const SCALE_FORMATS:[(u8,u8);339]=[")
		for _, f := range d.formats {
			fmt.Fprintf(idx, "(%d,%d),\n", f.base, f.bits)
		}
		fmt.Fprintln(idx, "];")
		fmt.Fprintln(idx, `#[cfg(feature = "scale-bits")]`)
	} else if d.direct {
		fmt.Fprintln(idx, `#[cfg(all(feature = "direct", not(feature = "scale-bits")))]`)
	} else {
		fmt.Fprintln(idx, `#[cfg(all(feature = "prepack", not(feature = "direct")))]`)
	}
	fmt.Fprintf(idx, "const PACK_INFO:(bool,usize,usize,u32)=(%t,%d,%d,%d);\n", ok, d.low, d.high, d.crc.Sum32())
	fmt.Printf("prepack direct=%t possible=%t packed=%d unchanged=%d codes=%d scales=%d spill=%d low_end=%d high_bytes=%d crc=%08x min_bits=%d\n", d.direct, ok, d.frames, d.plain, d.codes, d.scaleBytes, d.spill, d.low, d.high, d.crc.Sum32(), d.minBits)
}
