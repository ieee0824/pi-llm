package qpu

import (
	"math"
	"testing"
)

func TestQwenIntegerProbe(t *testing.T) {
	const U, Y uint32 = 0x40000000, 0x43000000
	code := program(t, "gemv4qwenimul")
	for id := range uint32(16) {
		out := map[uint32]uint32{}
		s := lane{id: id, memory: map[uint32]uint32{U: Y}, uniform: U, output: out}
		s.execute(code)
		if len(out) != 4 {
			t.Fatal("probe transactions")
		}
		for i, want := range []uint32{83886070, math.Float32bits(-3), math.Float32bits(-32767), 640} {
			if got := out[Y+64*uint32(i)+4*id]; got != want {
				t.Fatalf("probe %d got %x want %x", i, got, want)
			}
		}
	}
}

func TestQwenPacked(t *testing.T) {
	for _, name := range []string{"packed", "signed"} {
		t.Run(name, func(t *testing.T) { runPacked(t, name) })
	}
}
func runPacked(t *testing.T, name string) {
	const U, H, X, Y uint32 = 0x40000000, 0x41000000, 0x42000000, 0x43000000
	code := program(t, "gemv4qwen"+name)
	signed := name == "signed"
	for _, size := range [][2]uint32{{768, 64}, {4608, 896}, {768, 4864}} {
		m, k := size[0], size[1]
		groups := k / 32
		for _, id := range []uint32{0, 7, 16, 115, 191} {
			mem := map[uint32]uint32{}
			out := map[uint32]uint32{}
			start := id / 16 * 64
			for j, x := range []uint32{m / 768, Y + start, H + start, X, groups, m * 4} {
				mem[U+uint32(j)*4] = x
			}
			sample := func(j, a uint32) int {
				if j < 32 {
					return -127 + 254*int(a)
				}
				if j < 64 {
					return 127 - 254*int(a)
				}
				if signed && j >= 64 && j < 96 {
					// Maximal unsigned operand and opposite signs; only
					// two nonzero low terms, high lane includes zeros.
					if a == 0 && j == 64 {
						return 4095
					}
					if a == 0 || j >= 80 {
						return 0
					}
					if j%3 == 0 {
						return -255
					}
					return 255
				}
				return int((j*17+j/7+71*a+j*a*199+id)%255) - 127
			}
			for g := range groups {
				if signed {
					off := X + g*39*4
					bias := uint32(32768)
					for word := range uint32(4) {
						mem[off+4*(9*word+8)] = 0
					}
					for j := range uint32(32) {
						p := sample(g*32+j, 0) + 65536*sample(g*32+j, 1)
						if p < 0 {
							p = -p
							mem[off+4*(9*(j/8)+8)] |= 15 << ((j%4)*8 + (j/4%2)*4)
							bias += uint32(p)
						}
						mem[off+4*(j+j/8)] = uint32(p)
						bias -= uint32(8 * p)
					}
					mem[off+144] = bias
					mem[off+148] = math.Float32bits(1. / 128)
					mem[off+152] = math.Float32bits(1. / 64)
					continue
				}
				off := X + g*35*4
				v := uint32(0x80008000)
				for j := range uint32(32) {
					p := uint32(sample(g*32+j, 0) + (sample(g*32+j, 1)+128)*65536)
					mem[off+4*j] = p
					v -= 8 * p
				}
				mem[off+128] = v
				mem[off+132] = math.Float32bits(1. / 128)
				mem[off+136] = math.Float32bits(1. / 64)
			}
			want := map[uint32]float32{}
			for slot := range m / 192 {
				r := slot*192 + id
				for g := range groups {
					base := H + ((slot/4*groups+g)*5*768+slot%4*192+id)*4
					var dot [2]int
					for j := range uint32(32) {
						v := (r*19 + g*9 + j*7 + j/3 + g*j/17) % 16
						if g < 2 {
							v = 15 * (slot % 2)
						}
						mem[base+j/8*3072] |= v << ((j%4)*8 + (j/4%2)*4)
						for a := range uint32(2) {
							dot[a] += (int(v) - 8) * sample(g*32+j, a)
						}
					}
					scale := float32(int((r+g)%7)-3) / 256
					mem[base+4*3072] = math.Float32bits(scale)
					for a := range uint32(2) {
						want[Y+(a*m+r)*4] += float32(dot[a]) * float32(a+1) / 128 * scale
					}
				}
			}
			s := lane{uniform: U, id: id % 16, deep: true, memory: mem, output: out}
			s.execute(code)
			if len(out) != len(want) || len(s.requests) != int(m/192*5*groups) {
				t.Fatal("transaction count")
			}
			for ptr, x := range want {
				if v, ok := out[ptr]; !ok || math.Float32frombits(v) != x {
					t.Fatalf("m=%d k=%d id=%d addr=%08x want=%g got=%g", m, k, id, ptr, x, math.Float32frombits(v))
				}
			}
		}
	}
}
