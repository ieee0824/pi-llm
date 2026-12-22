//go:build sarafm

package main

import (
	"bytes"
	"testing"
)

func TestPackCodes(t *testing.T) {
	src := []byte{0, 1, 2, 3, 15, 14, 13, 12, 8, 10, 12, 14, 1, 3, 5, 7}
	dst := make([]byte, len(src)/2)
	if !packCodes(dst, src) || !bytes.Equal(dst, []byte{0xf0, 0xe1, 0xd2, 0xc3, 0x18, 0x3a, 0x5c, 0x7e}) {
		t.Fatalf("%x", dst)
	}
	if packCodes(dst, src[1:]) || packCodes(dst[1:], src) {
		t.Fatal("incomplete data accepted")
	}
	for i := range src {
		src[i] |= 16
		if packCodes(dst, src) {
			t.Fatal("out of range", i)
		}
		src[i] &= 15
	}
}
func TestPackBanks(t *testing.T) {
	d := newPackDigest(packLowLimit - 65)
	q := logical{codes: make([]byte, 256), peaks: []uint16{0x3f80}}
	f := pieceAt{pos: 63, size: 67}
	d.frame(f, q)
	if d.invalid || d.low != packLowLimit || d.high != 0 || d.spill != 64 {
		t.Fatal(d)
	}
	d.frame(f, q)
	if d.invalid || d.low != packLowLimit || d.high != 64 || d.spill != 128 {
		t.Fatal(d)
	}
	f.size = 2
	d.frame(f, q)
	if !d.invalid {
		t.Fatal("scale overrun not caught")
	}
}

// Observe the exact spans handed to the simulator. The in-frame scales
// follow the local codes, even when the rest goes to another bank.
func TestPackBankPlacement(t *testing.T) {
	d := newPackDigest(packLowLimit - 65)
	q := logical{codes: make([]byte, 256), peaks: []uint16{0x3f80}}
	for i := range q.codes {
		q.codes[i] = byte(i/128 + 1)
	}
	count := 0
	d.emit = func(pos, tail int, first, rest, scales []byte) {
		offsets := []int{packLowLimit - 64, packLowLimit}
		if count >= len(offsets) || pos != 64 || tail != offsets[count] ||
			!bytes.Equal(first, bytes.Repeat([]byte{0x11}, 64)) ||
			!bytes.Equal(rest, bytes.Repeat([]byte{0x22}, 64)) ||
			!bytes.Equal(scales, []byte{0x80, 0x3f}) {
			t.Fatalf("frame %d: %d %d %x %x %x", count, pos, tail, first, rest, scales)
		}
		count++
	}
	f := pieceAt{pos: 63, size: 67}
	d.frame(f, q)
	d.frame(f, q)
	if count != 2 || d.invalid || d.low != packLowLimit || d.high != 64 {
		t.Fatal(count, d)
	}
	d.high = packHighLimit
	d.frame(f, q)
	if count != 2 || d.high <= packHighLimit || d.fits() {
		t.Fatal("emitted an out-of-range upper spill")
	}
	d.high = 0
	q.codes[1] = 17
	d.frame(f, q)
	if count != 2 || !d.invalid {
		t.Fatal("emitted invalid codes")
	}
}

func TestPack16(t *testing.T) {
	for _, width := range []int{32, 384, 1280, 4096} {
		m := 32
		src := make([]byte, m*width)
		for i := range src {
			src[i] = byte((i + i/width + i/8 + i/(16*width)) & 15)
		}
		dst := make([]byte, len(src)/2)
		if !pack16(dst, src, m, width) {
			t.Fatal(width)
		}
		for bundle := 0; bundle < m/16; bundle++ {
			for lane := 0; lane < 16; lane++ {
				at := bundle*width*8 + lane*4
				for j := 0; j < width; j++ {
					word := dst[at+(j/8)*64+j%4]
					if word>>uint((j/4)%2*4)&15 != src[(bundle*16+lane)*width+j] {
						t.Fatal(width, bundle, lane, j)
					}
				}
			}
		}
		src[len(src)-1] = 16
		if pack16(dst, src, m, width) {
			t.Fatal("bad QPU code")
		}
	}
}

func TestScaleBits(t *testing.T) {
	for _, tc := range []struct {
		v             []uint16
		minBits, want int
	}{
		{[]uint16{0x7000, 0x71ff, 0x7200, 0x7300}, 2, 2},
		{[]uint16{0x7000, 0x71ff, 0x7200, 0x7300}, 4, 4},
		{[]uint16{0x7000, 0x71ff, 0x7200, 0x7400}, 2, 4},
		{[]uint16{0x7000, 0x71ff, 0x7200, 0x7f00}, 2, 4},
		{[]uint16{0x7000, 0x71ff, 0x7200, 0x8000}, 2, 8},
		{[]uint16{0x0001, 0xffff}, 4, 8},
		{[]uint16{0x4100}, 2, 8},
		{[]uint16{0xff12, 0xfe12, 0xfd12, 0xfc12}, 2, 2},
	} {
		layout := scaleRange(tc.v, tc.minBits)
		if layout.bits != tc.want {
			t.Fatal(tc, layout)
		}
		packed := layout.encode(tc.v)
		n := len(tc.v)
		if len(packed) != n+n*tc.want/8 {
			t.Fatal(len(packed))
		}
		b := layout.decode(packed, n)
		for i, x := range tc.v {
			if uint16(b[i])|uint16(b[n+i])<<8 != x {
				t.Fatalf("scale mismatch %v %x", tc, b)
			}
		}
	}
}
