package qpu

import (
	"fmt"
	"math"
	"testing"
)

// The fifth slot reads one independent stripe per four workers. The
// spare four workers duplicate the first stripe into a discarded suffix.
func TestQwenFive(t *testing.T) {
	testFive(t, 960)
}
func TestQwenFiveMixed(t *testing.T) {
	testFive(t, 896)
}
func testFive(t *testing.T, rows uint32) {
	const U, H, X, Y uint32 = 0x41000000, 0x45000000, 0x42000000, 0x43000000
	for _, n := range []uint32{1, 2} {
		full := program(t, fmt.Sprint("gemv4qwenfive", n))
		four := program(t, fmt.Sprint("gemv4qwenflow", n))
		for _, k := range []uint32{64, 896, 4864} {
			t.Run(fmt.Sprint(n, "/", k), func(t *testing.T) {
				groups := k / 32
				T := H + 768*k*5/8
				for _, id := range []uint32{0, 31, 63, 64, 111, 127, 128, 161, 191} {
					code, slots := full, uint32(5)
					if rows == 896 && id >= 128 {
						code, slots = four, 4
					}
					mem, out := map[uint32]uint32{}, map[uint32]uint32{}
					want := map[uint32]float32{}
					for a := range n {
						for slot := range slots {
							r := slot*192 + id
							for g := range groups {
								pitch := uint32(768)
								base := H + ((g*5)*pitch+r)*4
								live := r
								if slot == 4 {
									lane := id % 128
									live = 768 + lane
									pitch = 64
									base = T + ((lane/64*groups+g)*5*pitch+lane%64)*4
								}
								var part [4]float32
								for j := range uint32(32) {
									i := g*32 + j
									x := float32(int((5*a+i*17+i/31)%67)-33) / 64
									mem[X+4*(a+n*i)] = math.Float32bits(x)
									w := (live*5 + i*3 + i/9 + live/23) & 15
									mem[base+4*pitch*(j/8)] |= w << ((j%4)*8 + j/4%2*4)
									part[j%4] += (float32(w) - 8) * x
								}
								scale := float32(int((live*11+g*3)%27)-13) / 32
								mem[base+16*pitch] = math.Float32bits(scale)
								want[Y+4*(r+a*rows)] += ((part[0] + part[1]) + (part[2] + part[3])) * scale
							}
						}
					}
					first := id / 16 * 64
					for i, v := range []uint32{1, Y + first, H + first, X, groups, 4 * rows, T + (id/64%2)*64*k*5/8 + (id/16%4)*64} {
						mem[U+uint32(i)*4] = v
					}
					s := lane{deep: true, uniform: U, id: id % 16, memory: mem, output: out}
					s.execute(code)
					if len(out) != len(want) || len(s.requests) != int(groups*5*slots) {
						t.Fatal("wrong transaction count")
					}
					for i, ref := range want {
						v, ok := out[i]
						if !ok || !(math.Abs(float64(math.Float32frombits(v)-ref)) <= 0.0002*(1+math.Abs(float64(ref)))) {
							t.Fatalf("lane %d word %x: %g vs %g", id, i, math.Float32frombits(v), ref)
						}
					}
				}
			})
		}
	}
}
