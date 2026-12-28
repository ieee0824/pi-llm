//go:build nuc_lossless

package main

import (
	"bytes"
	"testing"
)

func TestFormat(t *testing.T) {
	var e encoder
	for _, k := range []int{A, B} {
		for _, groups := range []int{8, 64, 344} {
			limit := 16
			if k == B {
				limit = 64
			}
			for _, count := range []int{1, limit, limit + 1, 2} {
				buf := make([]byte, 320*groups)
				code := make([]byte, 256*groups)
				for i := range code {
					code[i] = byte(29*i + 15)
				}
				scales := make([]byte, 64*groups)
				for i := 0; i < len(scales)/4; i++ {
					x := uint32(i*456871) & 0xffffff
					if i%5 == 0 {
						x = 0
					}
					j := i % count
					if k == B {
						j = (i / 2) % count
					}
					high := byte(255 - j)
					if k == B && i%2 == 1 {
						high = byte(128 + j)
					}
					le.PutUint32(scales[4*i:], x|uint32(high)<<24)
				}
				e.epoch = ^uint32(0)
				data, compressed := e.pack(k, buf, code, scales)
				if compressed != (count <= limit && groups*8 > 64*(k+1)) {
					t.Fatal("wrong fallback", k, count)
				}
				back := make([]byte, len(scales))
				codes, ok := decode(k, compressed, data, back)
				if !ok || !bytes.Equal(back, scales) || !bytes.Equal(codes, code) {
					t.Fatal("corruption", k, count)
				}
				if _, ok := decode(k, compressed, data[:len(data)-1], back); ok {
					t.Fatal("truncated input")
				}
			}
		}
	}
}

func TestBits(t *testing.T) {
	var e encoder
	bits := []uint32{0, 0x80000000, 1, 0x807fffff, 0x7f800000, 0xff800000, 0x7fc01234, 0xffad1234, 0xffffffff, 0xbf800000, 0x4100000f, 0x3fffff00, 0x3f800000, 0x7f7fffff, 0xbf12345f, 0xf0ffffff}
	data := make([]byte, 64*24)
	for i := 0; i < len(data)/4; i++ {
		le.PutUint32(data[4*i:], bits[i%len(bits)])
	}
	for _, kind := range []int{A, B} {
		row, packed := e.pack(kind, make([]byte, 320*24), make([]byte, 256*24), data)
		out := make([]byte, len(data))
		if _, ok := decode(kind, packed, row, out); !packed || !ok || !bytes.Equal(out, data) {
			t.Fatal("changed bits", kind)
		}
	}
}
