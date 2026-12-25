package qpu

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// Generate only the addressable memory of one physical lane. There
// are two blocks to exercise both the slot increment and the wrap.
func TestQwenPlane(t *testing.T) {
	for _, mode := range []struct {
		name    string
		width   uint32
		prefill bool
	}{
		{"plane1", 1, false}, {"plane2", 2, false}, {"planepair", 2, true}, {"planequad", 4, true}, {"sixloop", 2, false}, {"six1", 1, false}, {"six2", 2, false}, {"sixpair", 2, true}, {"sixquad", 4, true}, {"flow1", 1, false}, {"flow2", 2, false}, {"fast1", 1, false}, {"fast2", 2, false}, {"four1", 1, false}, {"four2", 2, false},
		{"duo01", 1, false}, {"duo02", 2, false}, {"duo11", 1, false}, {"duo12", 2, false}, {"duo21", 1, false}, {"duo22", 2, false},
		{"stream1", 1, false}, {"stream2", 2, false},
	} {
		code := program(t, "gemv4qwen"+mode.name)
		limit := 0
		if mode.name[0] == 'd' {
			limit = 2 + int(mode.name[3]-'0')
		}
		raw := mode.prefill || mode.name[0] != 'p'
		for _, k := range []uint32{64, 896, 4864} {
			t.Run(fmt.Sprint(mode.name, "/", k), func(t *testing.T) {
				const U, H, X, Y uint32 = 0x41000000, 0x45000000, 0x42000000, 0x43000000
				const blocks uint32 = 2
				slots := uint32(4)
				if strings.HasPrefix(mode.name, "six") {
					slots = 6
				}
				pitch := 192 * slots
				m := blocks * pitch
				width := mode.width
				n := width
				if mode.prefill {
					n *= 2
				}
				input := func(a, j uint32) float32 { return float32(int((5*a+j*17+j/31)%67)-33) / 64 }
				weight := func(r, j uint32) uint32 { return (r*5 + j*3 + j/9 + r/23) & 15 }
				scale := func(r, g uint32) float32 { return float32(int((r*11+g*3)%27)-13) / 32 }
				for _, id := range []uint32{0, 7, 54, 111, 191} {
					mem, out := map[uint32]uint32{}, map[uint32]uint32{}
					groups := k / 32
					want := map[uint32]float32{}
					for a := range n {
						for g := range groups {
							var sum float32
							for j := range uint32(32) {
								x := input(a, g*32+j)
								if raw {
									mem[X+4*((a/width*k+32*g+j)*width+a%width)] = math.Float32bits(x)
								} else {
									sum += 8 * x
									if j%8 >= 4 {
										x /= 16
									}
									mem[X+4*((33*g+j)*width+a)] = math.Float32bits(x)
								}
							}
							if !raw {
								mem[X+4*((33*g+32)*width+a)] = math.Float32bits(sum)
							}
						}
						for slot := range slots * blocks {
							r := slot*192 + id
							for g := range groups {
								var dot [4]float32
								base := H + ((slot/slots*groups+g)*5*pitch+slot%slots*192+id)*4
								for j := range uint32(32) {
									i := 32*g + j
									w := weight(r, i)
									mem[base+4*pitch*(j/8)] |= w << ((j%4)*8 + (j/4%2)*4)
									dot[j%4] += (float32(w) - 8) * input(a, i)
								}
								mem[base+16*pitch] = math.Float32bits(scale(r, g))
								want[Y+4*(r+a*m)] += ((dot[0] + dot[1]) + (dot[2] + dot[3])) * scale(r, g)
							}
						}
					}
					first := id / 16 * 64
					uniforms := []uint32{blocks, Y + first, H + first, X, groups, 4 * m}
					if mode.prefill {
						uniforms = []uint32{slots * blocks, Y + first, H + first, H + first + 16*pitch, X, 4, k*(120*slots) - 768*(slots-1), n / width, width * k * 4, width * m * 4, groups, 1, 1, 768, 768, 0, 0, 4 * m}
					}
					for i, v := range uniforms {
						mem[U+uint32(i)*4] = v
					}
					s := lane{deep: limit > 0 || mode.name[0] == 'f' || slots == 6, limit: limit, uniform: U, id: id % 16, memory: mem, output: out}
					s.execute(code)
					if len(out) != len(want) || len(s.requests) != int(blocks*k/32*slots*5*n/width) {
						t.Fatal("wrong transaction count")
					}
					for i, ref := range want {
						v, ok := out[i]
						tol := 0.
						if !mode.prefill {
							tol = 0.0002 * (1 + math.Abs(float64(ref)))
						}
						if !ok || !(math.Abs(float64(math.Float32frombits(v)-ref)) <= tol) {
							t.Fatalf("index %x: %g vs %g", i, math.Float32frombits(v), ref)
						}
					}
				}
			})
		}
	}
}
