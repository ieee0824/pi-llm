package qpu

import (
	"fmt"
	"math"
	"testing"
)

func TestQwenProject(t *testing.T) {
	const U, H, X, Y uint32 = 0x41000000, 0x45000000, 0x42000000, 0x43000000
	for n := uint32(1); n <= 2; n++ {
		code := program(t, fmt.Sprintf("qwenproject%d", n))
		for id := range uint32(128) {
			mem, out := map[uint32]uint32{}, map[uint32]uint32{}
			worker := id / 16
			for i, v := range []uint32{H + worker*64, Y + worker*64, 111, X} {
				mem[U+4*uint32(i)] = v
			}
			var expected [2]float32
			for col := range n {
				var acc [8]float32
				for i := range uint32(896) {
					a := float32(int(i*443%73)-36+int(col)) / 37
					b := float32(int((i*71+id*31+i/43)%61)-30) / 32
					mem[H+(128*i+id)*4] = math.Float32bits(b)
					mem[X+(n*i+col)*4] = math.Float32bits(a)
					acc[i%8] += float32(a * b)
				}
				for _, u := range acc {
					expected[col] += u
				}
			}
			s := lane{uniform: U, id: id % 16, memory: mem, output: out, deep: true}
			s.execute(code)
			if len(out) != int(n) || len(s.requests) != 896 {
				t.Fatal("transaction count")
			}
			for i := range n {
				word, ok := out[Y+(i*128+id)*4]
				if !ok || math.Float32frombits(word) != expected[i] {
					t.Fatalf("col=%d id=%d actual=%g expected=%g", i, id, math.Float32frombits(word), expected[i])
				}
			}
		}
	}
}
