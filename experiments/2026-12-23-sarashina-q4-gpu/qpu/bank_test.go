package qpu

import (
	"fmt"
	"math"
	"testing"
)

// A work item covers four 16-row outputs and scans every packed
// plane exactly once. No reads are permitted beyond the final scale.
func TestQwenBank(t *testing.T) {
	code := program(t, "gemv4qwenbank")
	for _, k := range []uint32{64, 896, 4864} {
		for _, width := range []uint32{1, 2, 3, 4, 6, 12} {
			t.Run(fmt.Sprint(k, "/", width), func(t *testing.T) {
				const U, H, X, Y uint32 = 0x41000000, 0x45000000, 0x42000000, 0x43000000
				const tiles uint32 = 2
				pitch := width * 64
				input := func(j uint32) float32 { return float32(int((j*17+j/31)%67)-33) / 64 }
				weight := func(r, j uint32) uint32 { return (r*5 + j*3 + j/9 + r/23) & 15 }
				scale := func(r, g uint32) float32 { return float32(int((r*11+g*3)%27)-13) / 32 }
				for _, lane := range []uint32{0, 7, 15} {
					mem := map[uint32]uint32{}
					pos := H + 4*lane
					want := map[uint32]float32{}
					for b := range tiles {
						for g := range k / 32 {
							off := X + 4*33*g
							var sum float32
							for j := range uint32(32) {
								f := input(g*32 + j)
								sum += 8 * f
								if j%8 >= 4 {
									f /= 16
								}
								mem[off+4*j] = math.Float32bits(f)
							}
							mem[off+128] = math.Float32bits(sum)
							for a := range uint32(4) {
								r := (b*4+a)*width*16 + lane
								var dot float32
								for j := range uint32(32) {
									i := 32*g + j
									w := weight(r, i)
									mem[pos+pitch*(j/8)] |= w << ((j%4)*8 + (j/4%2)*4)
									dot += (float32(w) - 8) * input(i)
								}
								mem[pos+pitch*4] = math.Float32bits(scale(r, g))
								want[Y+4*r] += dot * scale(r, g)
								pos += 5 * pitch
							}
						}
					}
					for i, v := range []uint32{tiles, Y, H, X, pitch, 4 * pitch, k / 32, 0xc0000000 | (pitch - 64)} {
						mem[U+4*uint32(i)] = v
					}
					s := laneStateBank(U, lane, mem)
					s.execute(code)
					if len(s.output) != len(want) || len(s.requests) != int(tiles*k/32*20) {
						t.Fatal("wrong transaction count")
					}
					for i, ref := range want {
						v, ok := s.output[i]
						if !ok || !(math.Abs(float64(math.Float32frombits(v)-ref)) < 0.0002*(1+math.Abs(float64(ref)))) {
							t.Fatalf("index %x: %g vs %g", i, math.Float32frombits(v), ref)
						}
					}
				}
			})
		}
	}
}
func laneStateBank(base, id uint32, mem map[uint32]uint32) *lane {
	return &lane{uniform: base, id: id, memory: mem, output: map[uint32]uint32{}}
}
