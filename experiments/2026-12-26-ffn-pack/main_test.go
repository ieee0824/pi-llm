package main

import "testing"

func TestBoundaries(t *testing.T) {
	for c := byte(0); c < 16; c++ {
		v, n := code(c)
		for b := 0; b < 32; b++ {
			for _, fill := range []uint64{0, ^uint64(0)} {
				start := 64 - n - b
				field := uint64((1<<n)-1) << start
				buf := fill&^field | uint64(v)<<start
				hi, lo := uint32(buf>>32), uint32(buf)
				got, length := decode(hi<<b | lo>>(32-b))
				if got != c || length != n {
					t.Fatalf("code %d offset %d pad %x got %d/%d", c, b, fill, got, length)
				}
			}
		}
	}
}
