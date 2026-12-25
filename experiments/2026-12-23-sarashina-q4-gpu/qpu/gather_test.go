package qpu

import (
	"math"
	"testing"
)

func TestQwenGather(t *testing.T) {
	code := program(t, "gemv4qwengather")
	const U, H, X, Y, A, B uint32 = 0x41000000, 0x45000000, 0x42000000, 0x43000000, 0x44000000, 0x44001000
	const k uint32 = 896
	for id := range uint32(192) {
		worker, l := id/16, id%16
		input := func(j uint32) float32 { return float32(int((j*71+j/17)%113)-56) / 64 }
		mem, out := map[uint32]uint32{}, map[uint32]uint32{}
		var want float32
		r := id * 737 % 149760
		pitch := uint32(768)
		if id%3 == 1 {
			pitch = 64
			r = 149760 + id*71%1905
		}
		base := H + (r/pitch)*pitch*k*5/8 + (r%pitch)*4
		mem[A+4*id] = base
		mem[B+4*id] = 4 * pitch
		for g := range k / 32 {
			var dot [4]float32
			a := base + 20*g*pitch
			for j := range uint32(32) {
				p := g*32 + j
				w := (r*3 + p*5 + p/23 + r/123) & 15
				mem[X+4*p] = math.Float32bits(input(p))
				mem[a+4*pitch*(j/8)] |= w << ((j%4)*8 + (j/4%2)*4)
				dot[j%4] += (float32(w) - 8) * input(p)
			}
			sc := float32(int((r+g*7)%23)-11) / 32
			mem[a+16*pitch] = math.Float32bits(sc)
			want += ((dot[0] + dot[1]) + (dot[2] + dot[3])) * sc
		}
		for i, v := range []uint32{1, Y + 64*worker, A + 64*worker, B + 64*worker, X, 4, 0, 0, 0, 0, k / 32, 0xc0000000} {
			mem[U+4*uint32(i)] = v
		}
		s := lane{uniform: U, id: l, memory: mem, output: out}
		s.execute(code)
		if len(out) != 1 || len(s.requests) != int(k/32*5+2) {
			t.Fatal("transaction count")
		}
		if v, ok := out[Y+4*id]; !ok || math.Float32frombits(v) != want {
			t.Fatalf("id %d row %d: got %g, want %g", id, r, math.Float32frombits(v), want)
		}
	}
}
